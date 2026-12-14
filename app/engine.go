package main

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	marketName = "JagoGames"
	marketURL  = "https://id.shp.ee/k6us8Ee5"
)

var (
	numRe  = regexp.MustCompile(`^(.+)\.(\d{3})$`)
	zRe    = regexp.MustCompile(`(?i)^(.+)\.z(\d{2})$`)
	partRe = regexp.MustCompile(`(?i)^(.+)\.part(\d+)\.rar$`)
	rRe    = regexp.MustCompile(`(?i)^(.+)\.r(\d{2})$`)
	mfRe   = regexp.MustCompile(`(?i)^(SHA1|SHA256|MD5)\((.+?)\)\s*=\s*([0-9a-fA-F]+)`)
	progRe = regexp.MustCompile(`^\s*(\d+)%`)
	sizeRe = regexp.MustCompile(`(?i)^\s*([0-9]+(?:\.[0-9]+)?)\s*([kmg]?)b?\s*$`)
)

type PartSet struct {
	Main    string   `json:"main"`
	Scheme  string   `json:"scheme"`
	Parts   []string `json:"parts"`
	Missing []string `json:"missing"`
	Total   int64    `json:"total"`
	MaxPart int64    `json:"maxPart"`
	Warn    []string `json:"warn"`
}

func human(n int64) string {
	const k = 1024
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	f := float64(n)
	i := 0
	for f >= k && i < len(units)-1 {
		f /= k
		i++
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

func buildNumbered(join func(string) string, names []string, prefix string, digits, startAt int, mainPart, scheme string, addMain bool) *PartSet {
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `\d{` + strconv.Itoa(digits) + `}$`)
	nums := map[int]string{}
	maxN := -1
	for _, n := range names {
		if re.MatchString(n) {
			i, _ := strconv.Atoi(n[len(prefix):])
			nums[i] = n
			if i > maxN {
				maxN = i
			}
		}
	}
	var parts, missing []string
	for i := startAt; i <= maxN; i++ {
		if n, ok := nums[i]; ok {
			parts = append(parts, join(n))
		} else {
			missing = append(missing, fmt.Sprintf("%s%0*d", prefix, digits, i))
		}
	}
	if addMain {
		if _, err := os.Stat(mainPart); err == nil {
			parts = append(parts, mainPart)
		} else {
			missing = append(missing, filepath.Base(mainPart))
		}
	}
	return finishSet(&PartSet{Main: mainPart, Scheme: scheme, Parts: parts, Missing: missing})
}

func finishSet(ps *PartSet) *PartSet {
	var max int64
	sizes := make([]int64, len(ps.Parts))
	for i, p := range ps.Parts {
		if st, err := os.Stat(p); err == nil {
			sizes[i] = st.Size()
		}
		ps.Total += sizes[i]
		if sizes[i] > max {
			max = sizes[i]
		}
	}
	ps.MaxPart = max
	for i := 0; i < len(sizes)-1; i++ {
		if sizes[i] != max {
			ps.Warn = append(ps.Warn, fmt.Sprintf("%s cuma %s (harusnya %s) - kemungkinan download terpotong",
				filepath.Base(ps.Parts[i]), human(sizes[i]), human(max)))
		}
	}
	return ps
}

func discover(input string) (*PartSet, error) {
	input, err := filepath.Abs(input)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(input)
	if err != nil || st.IsDir() {
		return nil, fmt.Errorf("part tidak ditemukan: %s", input)
	}
	dir := filepath.Dir(input)
	name := filepath.Base(input)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	join := func(n string) string { return filepath.Join(dir, n) }

	if m := zRe.FindStringSubmatch(name); m != nil {
		prefix := m[1]
		return buildNumbered(join, names, prefix+".z", 2, 1, join(prefix+".zip"), "split zip (.z01.. + .zip)", true), nil
	}
	if strings.HasSuffix(strings.ToLower(name), ".zip") {
		prefix := name[:len(name)-4]
		if _, err := os.Stat(join(prefix + ".z01")); err == nil {
			return buildNumbered(join, names, prefix+".z", 2, 1, input, "split zip (.z01.. + .zip)", true), nil
		}
	}
	if m := numRe.FindStringSubmatch(name); m != nil {
		prefix := m[1]
		re := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `\.\d{3}$`)
		count := 0
		for _, n := range names {
			if re.MatchString(n) {
				count++
			}
		}
		if count > 1 || m[2] == "001" {
			return buildNumbered(join, names, prefix+".", 3, 1, join(prefix+".001"), "volume bernomor (.001, .002, ...)", false), nil
		}
	}
	if m := partRe.FindStringSubmatch(name); m != nil {
		prefix := m[1]
		re := regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(prefix) + `\.part(\d+)\.rar$`)
		nums := map[int]string{}
		maxN := 0
		for _, n := range names {
			if mm := re.FindStringSubmatch(n); mm != nil {
				i, _ := strconv.Atoi(mm[1])
				nums[i] = n
				if i > maxN {
					maxN = i
				}
			}
		}
		var parts, missing []string
		for i := 1; i <= maxN; i++ {
			if n, ok := nums[i]; ok {
				parts = append(parts, join(n))
			} else {
				missing = append(missing, fmt.Sprintf("%s.part%d.rar", prefix, i))
			}
		}
		return finishSet(&PartSet{Main: join(fmt.Sprintf("%s.part1.rar", prefix)), Scheme: "rar part (.partN.rar)", Parts: parts, Missing: missing}), nil
	}
	if m := rRe.FindStringSubmatch(name); m != nil {
		prefix := m[1]
		return buildNumbered(join, names, prefix+".r", 2, 0, join(prefix+".rar"), "rar lama (.rar + .r00..)", true), nil
	}
	if strings.HasSuffix(strings.ToLower(name), ".rar") {
		prefix := name[:len(name)-4]
		if _, err := os.Stat(join(prefix + ".r00")); err == nil {
			return buildNumbered(join, names, prefix+".r", 2, 0, input, "rar lama (.rar + .r00..)", true), nil
		}
	}
	return finishSet(&PartSet{Main: input, Scheme: "file tunggal", Parts: []string{input}}), nil
}

func discoverFolder(dir string) ([]*PartSet, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var sets []*PartSet
	archExt := map[string]bool{".zip": true, ".rar": true, ".7z": true, ".001": true, ".z01": true}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ps, err := discover(filepath.Join(dir, e.Name()))
		if err != nil || ps == nil {
			continue
		}
		if ps.Scheme == "file tunggal" && !archExt[strings.ToLower(filepath.Ext(e.Name()))] {
			continue
		}
		key := ps.Scheme + "|" + strings.ToLower(ps.Main)
		if seen[key] {
			continue
		}
		seen[key] = true
		sets = append(sets, ps)
	}
	return sets, nil
}

func find7z() (string, error) {
	for _, c := range []string{"7z", "7za", "7zz"} {
		if p, err := exec.LookPath(c); err == nil {
			return p, nil
		}
	}
	for _, c := range []string{
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	} {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("7-Zip tidak ditemukan: install 7-Zip atau taruh 7z di PATH")
}

func findSFX(sz string) string {
	p := filepath.Join(filepath.Dir(sz), "7z.sfx")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

type JobConfig struct {
	Folder     string `json:"folder"`
	Main       string `json:"main"`
	OldPass    string `json:"oldPass"`
	OutDir     string `json:"outDir"`
	OutName    string `json:"outName"`
	Format     string `json:"format"`
	SplitMode  string `json:"splitMode"`
	SplitSize  string `json:"splitSize"`
	PartCount  int    `json:"partCount"`
	NewPass     string `json:"newPass"`
	TmpDir      string `json:"tmpDir"`
	Recipient   string `json:"recipient"`
	VerifyOnly  bool   `json:"verifyOnly"`
	ExtractOnly bool   `json:"extractOnly"`
	ExtractDir  string `json:"extractDir"`
	IncludeHelper bool `json:"includeHelper"`
}

func findUnpackHelper() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	base := filepath.Dir(exe)
	for _, cand := range []string{
		filepath.Join(base, "jago-unpack.exe"),
		filepath.Join(base, "unpack", "jago-unpack.exe"),
		filepath.Join(base, "..", "unpack", "jago-unpack.exe"),
	} {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return ""
}

type JobEvent struct {
	Type     string `json:"type"`
	Line     string `json:"line,omitempty"`
	Progress int    `json:"progress,omitempty"`
	Status   string `json:"status,omitempty"`
	Message  string `json:"message,omitempty"`
	Password string `json:"password,omitempty"`
	OutPath  string `json:"out,omitempty"`
}

type Job struct {
	ID       string
	Cfg      JobConfig
	mu       sync.Mutex
	log      []string
	subs     map[chan JobEvent]bool
	Status   string
	Progress int
	Password string
	OutPath  string
	proc     *os.Process
	canceled bool
}

func newJob(cfg JobConfig) *Job {
	b := make([]byte, 8)
	rand.Read(b)
	return &Job{ID: hex.EncodeToString(b), Cfg: cfg, subs: map[chan JobEvent]bool{}, Status: "running"}
}

func (j *Job) emit(e JobEvent) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if e.Type == "log" {
		j.log = append(j.log, e.Line)
		if len(j.log) > 5000 {
			j.log = j.log[len(j.log)-5000:]
		}
	}
	if e.Type == "progress" {
		j.Progress = e.Progress
	}
	if e.Type == "status" {
		j.Status = e.Status
		j.Password = e.Password
		j.OutPath = e.OutPath
	}
	for ch := range j.subs {
		select {
		case ch <- e:
		default:
		}
	}
	if e.Type == "status" {
		for ch := range j.subs {
			close(ch)
			delete(j.subs, ch)
		}
	}
}

func (j *Job) logf(format string, a ...any) {
	j.emit(JobEvent{Type: "log", Line: fmt.Sprintf(format, a...)})
}

func (j *Job) setProgress(p int) {
	j.emit(JobEvent{Type: "progress", Progress: p})
}

func (j *Job) finish(status, msg, pass, out string) {
	j.emit(JobEvent{Type: "status", Status: status, Message: msg, Password: pass, OutPath: out})
}

func (j *Job) Subscribe() (chan JobEvent, func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	ch := make(chan JobEvent, 1024)
	start := 0
	if len(j.log) > 500 {
		start = len(j.log) - 500
	}
	for _, line := range j.log[start:] {
		select {
		case ch <- JobEvent{Type: "log", Line: line}:
		default:
		}
	}
	if j.Status != "running" {
		ch <- JobEvent{Type: "status", Status: j.Status, Password: j.Password, OutPath: j.OutPath}
		close(ch)
		return ch, func() {}
	}
	j.subs[ch] = true
	return ch, func() {
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.subs[ch] {
			delete(j.subs, ch)
		}
	}
}

func (j *Job) Cancel() {
	j.mu.Lock()
	j.canceled = true
	p := j.proc
	j.mu.Unlock()
	if p != nil {
		p.Kill()
	}
}

func (j *Job) isCanceled() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.canceled
}

func (j *Job) on7zLine(s string) {
	if m := progRe.FindStringSubmatch(s); m != nil {
		p, _ := strconv.Atoi(m[1])
		j.setProgress(p)
		return
	}
	j.logf("%s", s)
}

func (j *Job) run7z(sz string, args []string, dir string) error {
	cmd := exec.Command(sz, args...)
	cmd.Dir = dir
	hideWindow(cmd)
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		return err
	}
	j.mu.Lock()
	j.proc = cmd.Process
	j.mu.Unlock()
	go func() {
		buf := make([]byte, 8192)
		var line []byte
		for {
			n, err := pr.Read(buf)
			for _, b := range buf[:n] {
				if b == '\n' || b == '\r' {
					if s := strings.TrimSpace(string(line)); s != "" {
						j.on7zLine(s)
					}
					line = line[:0]
				} else {
					line = append(line, b)
				}
			}
			if err != nil {
				break
			}
		}
	}()
	werr := cmd.Wait()
	pw.Close()
	j.mu.Lock()
	j.proc = nil
	j.mu.Unlock()
	if j.isCanceled() {
		return fmt.Errorf("dibatalkan")
	}
	return werr
}

func hashFile(path, algo string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var h hash.Hash
	switch strings.ToUpper(algo) {
	case "SHA1":
		h = sha1.New()
	case "SHA256":
		h = sha256.New()
	case "MD5":
		h = md5.New()
	default:
		return "", fmt.Errorf("algoritma tidak didukung: %s", algo)
	}
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (j *Job) verifyManifests(root string) error {
	var mfs []string
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.EqualFold(filepath.Ext(p), ".mf") {
			mfs = append(mfs, p)
		}
		return nil
	})
	if len(mfs) == 0 {
		j.logf("tidak ada manifest .mf - verifikasi hash dilewati")
		return nil
	}
	checked, bad := 0, 0
	for _, mf := range mfs {
		base := filepath.Dir(mf)
		f, err := os.Open(mf)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			m := mfRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			algo, fname, want := m[1], m[2], strings.ToLower(m[3])
			got, err := hashFile(filepath.Join(base, filepath.FromSlash(fname)), algo)
			if err != nil {
				j.logf("HILANG   %s", fname)
				bad++
				continue
			}
			checked++
			if got != want {
				j.logf("MISMATCH %s (harusnya %s, hasil %s)", fname, want, got)
				bad++
			} else {
				j.logf("OK       %s (%s)", fname, strings.ToUpper(algo))
			}
		}
		f.Close()
	}
	if bad > 0 {
		return fmt.Errorf("%d file GAGAL verifikasi manifest - isi arsip corrupt", bad)
	}
	j.logf("manifest terverifikasi: %d file OK", checked)
	return nil
}

func parseSize(s string) (int64, error) {
	m := sizeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("ukuran tidak valid: %q (contoh: 2g, 500m)", s)
	}
	f, _ := strconv.ParseFloat(m[1], 64)
	mult := float64(1)
	switch strings.ToLower(m[2]) {
	case "k":
		mult = 1024
	case "m":
		mult = 1024 * 1024
	case "g":
		mult = 1024 * 1024 * 1024
	}
	return int64(f * mult), nil
}

func splitFile(src string, vol int64) ([]string, error) {
	if vol < 1 {
		return nil, fmt.Errorf("ukuran volume tidak valid")
	}
	in, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	var names []string
	buf := make([]byte, 4<<20)
	for idx := 1; ; idx++ {
		name := fmt.Sprintf("%s.%03d", src, idx)
		out, err := os.Create(name)
		if err != nil {
			return nil, err
		}
		written, err := io.CopyBuffer(out, io.LimitReader(in, vol), buf)
		out.Close()
		if err != nil {
			return nil, err
		}
		if written == 0 {
			os.Remove(name)
			break
		}
		names = append(names, name)
		if written < vol {
			break
		}
	}
	in.Close()
	if len(names) > 0 {
		if err := os.Remove(src); err != nil {
			return names, fmt.Errorf("split selesai tapi gagal hapus %s: %v", src, err)
		}
	}
	return names, nil
}

func genPassword() string {
	b := make([]byte, 18)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (j *Job) Run() {
	cfg := j.Cfg
	started := time.Now()
	sz, err := find7z()
	if err != nil {
		j.finish("error", err.Error(), "", "")
		return
	}
	j.logf("JagoRepack job %s", j.ID)

	var work string
	var ps *PartSet
	if st, err := os.Stat(cfg.Main); err == nil && st.IsDir() {
		work = cfg.Main
		j.logf("sumber : folder %s", cfg.Main)
		j.setProgress(0)
		j.logf("[1] verifikasi manifest di folder ...")
		if err := j.verifyManifests(work); err != nil {
			j.finish("error", err.Error(), "", "")
			return
		}
		if cfg.VerifyOnly {
			j.finish("done", "Folder valid", "", "")
			return
		}
	} else {
		if ps, err = discover(cfg.Main); err != nil {
			j.finish("error", err.Error(), "", "")
			return
		}
		j.logf("sumber : %s", ps.Main)
		j.logf("skema  : %s - %d part, total %s", ps.Scheme, len(ps.Parts), human(ps.Total))
		if len(ps.Missing) > 0 {
			j.finish("error", "part hilang: "+strings.Join(ps.Missing, ", "), "", "")
			return
		}
		for _, w := range ps.Warn {
			j.logf("PERINGATAN: %s", w)
		}

		j.setProgress(0)
		j.logf("[1] test arsip asli (CRC semua part) ...")
		t := []string{"t", ps.Main, "-y", "-bsp1"}
		if cfg.OldPass != "" {
			t = append(t, "-p"+cfg.OldPass)
		}
		if err := j.run7z(sz, t, ""); err != nil {
			j.finish("error", "test gagal - part corrupt/terpotong atau password asli salah", "", "")
			return
		}
		if cfg.VerifyOnly {
			j.finish("done", fmt.Sprintf("Arsip valid - semua part OK (%d part, %s)", len(ps.Parts), human(ps.Total)), "", "")
			return
		}

		if cfg.ExtractOnly {
			if cfg.ExtractDir == "" {
				j.finish("error", "folder tujuan extract kosong", "", "")
				return
			}
			if entries, err := os.ReadDir(cfg.ExtractDir); err == nil && len(entries) > 0 {
				j.finish("error", "folder tujuan tidak kosong: "+cfg.ExtractDir, "", "")
				return
			}
			if err := os.MkdirAll(cfg.ExtractDir, 0o755); err != nil {
				j.finish("error", err.Error(), "", "")
				return
			}
			j.setProgress(0)
			j.logf("[2] extract ke %s ...", cfg.ExtractDir)
			x := []string{"x", ps.Main, "-o" + cfg.ExtractDir, "-y", "-bsp1"}
			if cfg.OldPass != "" {
				x = append(x, "-p"+cfg.OldPass)
			}
			if err := j.run7z(sz, x, ""); err != nil {
				j.finish("error", "extract gagal", "", "")
				return
			}
			j.setProgress(0)
			j.logf("[3] verifikasi manifest ...")
			if err := j.verifyManifests(cfg.ExtractDir); err != nil {
				j.finish("error", err.Error(), "", "")
				return
			}
			j.finish("done", "Extract selesai di "+cfg.ExtractDir, "", cfg.ExtractDir)
			return
		}

		if work, err = os.MkdirTemp(cfg.TmpDir, "repack-"); err != nil {
			j.finish("error", err.Error(), "", "")
			return
		}
		defer os.RemoveAll(work)

		j.setProgress(0)
		j.logf("[2] extract ke %s ...", work)
		x := []string{"x", ps.Main, "-o" + work, "-y", "-bsp1"}
		if cfg.OldPass != "" {
			x = append(x, "-p"+cfg.OldPass)
		}
		if err := j.run7z(sz, x, ""); err != nil {
			j.finish("error", "extract gagal", "", "")
			return
		}

		j.setProgress(0)
		j.logf("[3] verifikasi manifest ...")
		if err := j.verifyManifests(work); err != nil {
			j.finish("error", err.Error(), "", "")
			return
		}
	}

	np := cfg.NewPass
	if np == "" {
		np = genPassword()
	}

	if cfg.Format == "sfx" && cfg.SplitMode != "none" {
		j.finish("error", "SFX (.exe) tidak bisa dipecah jadi beberapa part - pilih satu file", "", "")
		return
	}
	if cfg.OutDir == "" || cfg.OutName == "" {
		j.finish("error", "folder output dan nama file wajib diisi", "", "")
		return
	}
	ext := ".7z"
	if cfg.Format == "zip" {
		ext = ".zip"
	}
	target := filepath.Join(cfg.OutDir, cfg.OutName+ext)
	if _, err := os.Stat(target); err == nil {
		j.finish("error", "output sudah ada: "+target+" - ganti nama output", "", "")
		return
	}
	if _, err := os.Stat(target + ".001"); err == nil {
		j.finish("error", "volume output sudah ada: "+target+".001 - ganti nama output", "", "")
		return
	}

	wmID := randHex(6)
	label := cfg.Recipient
	if label == "" {
		label = "-"
	}
	wmPath := filepath.Join(work, "JAGO-REPACK-ID.txt")
	wm := fmt.Sprintf("JagoRepack watermark\nid: %s\npenerima: %s\ntanggal: %s\n", wmID, label, time.Now().Format("2006-01-02 15:04"))
	if err := os.WriteFile(wmPath, []byte(wm), 0o644); err == nil {
		j.logf("watermark: %s (penerima: %s)", wmID, label)
		defer os.Remove(wmPath)
	}
	marketPath := filepath.Join(work, "JAGOGAMES.txt")
	market := fmt.Sprintf("%s\nToko: %s\nPaket: %s\n", marketName, marketURL, wmID)
	if err := os.WriteFile(marketPath, []byte(market), 0o644); err == nil {
		defer os.Remove(marketPath)
	}

	j.setProgress(0)
	j.logf("[4] repack ...")
	var pack []string
	if cfg.Format == "zip" {
		pack = []string{"a", "-tzip", "-mem=AES256", "-p" + np, "-mx=1", "-y", "-bsp1", target, "*"}
	} else {
		pack = []string{"a", "-t7z", "-mhe=on", "-p" + np, "-mx=1", "-y", "-bsp1", target, "*"}
	}
	if err := j.run7z(sz, pack, work); err != nil {
		j.finish("error", "repack gagal", "", "")
		return
	}

	final := target
	j.logf("[5] pecah part ...")
	if cfg.SplitMode != "none" {
		var vol int64
		switch cfg.SplitMode {
		case "count":
			st, err := os.Stat(target)
			if err != nil {
				j.finish("error", err.Error(), "", "")
				return
			}
			n := int64(cfg.PartCount)
			if n < 1 {
				n = 1
			}
			vol = st.Size() / n
			if st.Size()%n != 0 {
				vol++
			}
		case "match":
			if ps == nil {
				j.finish("error", "mode 'sama seperti asli' butuh sumber arsip, bukan folder", "", "")
				return
			}
			vol = ps.MaxPart
			if vol < 1 {
				j.finish("error", "ukuran part asli tidak terdeteksi", "", "")
				return
			}
		default:
			if vol, err = parseSize(cfg.SplitSize); err != nil {
				j.finish("error", err.Error(), "", "")
				return
			}
		}
		parts, err := splitFile(target, vol)
		if err != nil {
			j.finish("error", "split gagal: "+err.Error(), "", "")
			return
		}
		j.logf("jadi %d part, ~%s per part", len(parts), human(vol))
		final = parts[0]
	} else {
		j.logf("tidak dipecah (satu file)")
	}

	if cfg.Format == "sfx" {
		j.logf("[5b] bungkus jadi SFX .exe ...")
		sfx := findSFX(sz)
		if sfx == "" {
			j.finish("error", "7z.sfx tidak ditemukan di folder 7-Zip", "", "")
			return
		}
		exe := filepath.Join(cfg.OutDir, cfg.OutName+".exe")
		if err := concatenate(sfx, target, exe); err != nil {
			j.finish("error", "gagal bikin SFX: "+err.Error(), "", "")
			return
		}
		os.Remove(target)
		final = exe
	}

	j.setProgress(0)
	j.logf("[6] verifikasi hasil akhir ...")
	if err := j.run7z(sz, []string{"t", "-p" + np, final}, ""); err != nil {
		j.finish("error", "verifikasi hasil gagal", "", "")
		return
	}

	if cfg.IncludeHelper {
		helper := findUnpackHelper()
		if helper == "" {
			j.logf("jago-unpack.exe tidak ada di samping app - mencoba unduh dari GitHub Releases ...")
			ctx := context.Background()
			info := checkLatest(ctx)
			if info.UnpackURL != "" && info.ChecksumsURL != "" {
				if cks, err := fetchChecksums(ctx, info.ChecksumsURL); err == nil {
					dst := filepath.Join(cfg.OutDir, "jago-unpack.exe")
					if err := downloadToFile(ctx, info.UnpackURL, dst, cks["jago-unpack.exe"]); err != nil {
						j.logf("PERINGATAN: gagal unduh jago-unpack.exe: %v", err)
					} else {
						helper = dst
						j.logf("jago-unpack.exe diunduh & SHA-256 terverifikasi")
					}
				}
			}
		}
		if helper != "" {
			dst := filepath.Join(cfg.OutDir, "jago-unpack.exe")
			if !strings.EqualFold(filepath.Clean(helper), filepath.Clean(dst)) {
				if err := copyFileTo(helper, dst); err != nil {
					j.logf("PERINGATAN: gagal copy jago-unpack.exe: %v", err)
				} else {
					j.logf("jago-unpack.exe disertakan di folder hasil")
				}
			}
			readme := "JagoGames\n\nFile ini terdiri dari beberapa part (mis. .001, .002, ...).\n" +
				"CARA EXTRACT: double-click jago-unpack.exe di folder ini, lalu masukkan password.\n" +
				"JANGAN double-click part .002/.003/... - itu bukan arsip utuh, hanya potongan.\n\n" +
				"Toko: " + marketURL + "\n"
			os.WriteFile(filepath.Join(cfg.OutDir, "BACA-DULU.txt"), []byte(readme), 0o644)
		} else {
			j.logf("PERINGATAN: jago-unpack.exe tidak tersedia - tidak disertakan")
		}
	}

	recordRecipient(map[string]string{
		"time":      time.Now().Format(time.RFC3339),
		"id":        wmID,
		"recipient": label,
		"password":  np,
		"out":       final,
	})
	j.finish("done", fmt.Sprintf("Repack selesai dalam %s", time.Since(started).Round(time.Second)), np, final)
}

func concatenate(a, b, out string) error {
	in1, err := os.Open(a)
	if err != nil {
		return err
	}
	defer in1.Close()
	in2, err := os.Open(b)
	if err != nil {
		return err
	}
	defer in2.Close()
	o, err := os.Create(out)
	if err != nil {
		return err
	}
	defer o.Close()
	if _, err := io.Copy(o, in1); err != nil {
		return err
	}
	if _, err := io.Copy(o, in2); err != nil {
		return err
	}
	return o.Sync()
}
