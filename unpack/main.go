package main

import (
	"bufio"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"flag"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

//go:embed assets/7z.exe assets/7z.dll
var assets embed.FS

const (
	marketName = "JagoGames"
	marketURL  = "https://id.shp.ee/k6us8Ee5"
)

var version = "dev"

var (
	numRe  = regexp.MustCompile(`^(.+)\.(\d{3})$`)
	zRe    = regexp.MustCompile(`(?i)^(.+)\.z(\d{2})$`)
	partRe = regexp.MustCompile(`(?i)^(.+)\.part(\d+)\.rar$`)
	rRe    = regexp.MustCompile(`(?i)^(.+)\.r(\d{2})$`)
	mfRe   = regexp.MustCompile(`(?i)^(SHA1|SHA256|MD5)\((.+?)\)\s*=\s*([0-9a-fA-F]+)`)
)

type PartSet struct {
	Main    string
	Scheme  string
	Parts   []string
	Missing []string
	Total   int64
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

func finishSet(ps *PartSet) *PartSet {
	for _, p := range ps.Parts {
		if st, err := os.Stat(p); err == nil {
			ps.Total += st.Size()
		}
	}
	return ps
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

func discover(input string) (*PartSet, error) {
	input, err := filepath.Abs(input)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(input)
	if err != nil || st.IsDir() {
		return nil, fmt.Errorf("tidak ditemukan: %s", input)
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
	return finishSet(&PartSet{Main: input, Scheme: "file tunggal", Parts: []string{input}}), nil
}

func discoverFolder(dir string) []*PartSet {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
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
	return sets
}

func unpack7z() (string, error) {
	dir := filepath.Join(os.TempDir(), "ova-unpack-7z")
	exe := filepath.Join(dir, "7z.exe")
	if _, err := os.Stat(exe); err == nil {
		return exe, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for _, f := range []string{"7z.exe", "7z.dll"} {
		b, err := assets.ReadFile("assets/" + f)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o755); err != nil {
			return "", err
		}
	}
	return exe, nil
}

func run7z(sz string, args ...string) error {
	fmt.Printf("+ 7z %s\n", strings.Join(args, " "))
	cmd := exec.Command(sz, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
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

func verifyManifests(root string) error {
	var mfs []string
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.EqualFold(filepath.Ext(p), ".mf") {
			mfs = append(mfs, p)
		}
		return nil
	})
	if len(mfs) == 0 {
		fmt.Println("(tidak ada manifest .mf - verifikasi hash dilewati)")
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
				fmt.Printf("  HILANG   %s\n", fname)
				bad++
				continue
			}
			checked++
			if got != want {
				fmt.Printf("  MISMATCH %s\n", fname)
				bad++
			} else {
				fmt.Printf("  OK       %s\n", fname)
			}
		}
		f.Close()
	}
	if bad > 0 {
		return fmt.Errorf("%d file GAGAL verifikasi - data corrupt, download ulang", bad)
	}
	fmt.Printf("manifest OK: %d file\n", checked)
	return nil
}

func fatal(msg string) {
	fmt.Println()
	fmt.Println("GAGAL:", msg)
	os.Exit(1)
}

func main() {
	dir := flag.String("dir", ".", "folder berisi part")
	pass := flag.String("pass", "", "password arsip")
	out := flag.String("out", "", "folder hasil extract (default: folder part)")
	part := flag.String("part", "", "part spesifik (default: otomatis deteksi)")
	open := flag.Bool("open", false, "buka web market setelah selesai")
	nopause := flag.Bool("nopause", false, "jangan tunggu Enter di akhir")
	showVersion := flag.Bool("version", false, "cetak versi lalu keluar")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	fmt.Printf("%s - extract helper %s\n\n", marketName, version)

	if !*nopause {
		defer func() {
			fmt.Println()
			fmt.Print("Tekan Enter untuk keluar ...")
			bufio.NewReader(os.Stdin).ReadString('\n')
		}()
	}

	sz, err := unpack7z()
	if err != nil {
		fatal("gagal menyiapkan 7-Zip internal: " + err.Error())
	}

	var ps *PartSet
	if *part != "" {
		if ps, err = discover(*part); err != nil {
			fatal(err.Error())
		}
	} else {
		sets := discoverFolder(*dir)
		if len(sets) == 0 {
			fatal("tidak ada arsip terdeteksi di folder " + *dir)
		}
		if len(sets) > 1 {
			fmt.Println("Ditemukan beberapa arsip:")
			for i, s := range sets {
				fmt.Printf("  %d. %s  (%s, %d part, %s)\n", i+1, filepath.Base(s.Main), s.Scheme, len(s.Parts), human(s.Total))
			}
			fmt.Print("Pilih nomor: ")
			var n int
			fmt.Scanln(&n)
			if n < 1 || n > len(sets) {
				n = 1
			}
			ps = sets[n-1]
		} else {
			ps = sets[0]
		}
	}

	fmt.Println()
	fmt.Printf("Arsip : %s\n", ps.Main)
	fmt.Printf("Skema : %s - %d part, total %s\n", ps.Scheme, len(ps.Parts), human(ps.Total))
	if len(ps.Missing) > 0 {
		fmt.Println()
		fmt.Println("!!! PART HILANG:")
		for _, m := range ps.Missing {
			fmt.Println("   -", m)
		}
		fatal("download dulu semua part yang hilang, lalu jalankan lagi")
	}
	fmt.Printf("Semua part lengkap - extract selalu dimulai dari part pertama (%s)\n\n", filepath.Base(ps.Main))

	pw := *pass
	if pw == "" {
		fmt.Print("Password: ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		pw = strings.TrimSpace(line)
	}

	outDir := *out
	if outDir == "" {
		outDir = filepath.Dir(ps.Main)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fatal(err.Error())
	}

	fmt.Println()
	fmt.Println("[1/3] test CRC semua part ...")
	if err := run7z(sz, "t", ps.Main, "-y", "-p"+pw); err != nil {
		fatal("test gagal - part corrupt/terpotong atau password salah")
	}

	fmt.Println()
	fmt.Println("[2/3] extract ...")
	if err := run7z(sz, "x", ps.Main, "-o"+outDir, "-y", "-p"+pw); err != nil {
		fatal("extract gagal")
	}

	fmt.Println()
	fmt.Println("[3/3] verifikasi manifest ...")
	if err := verifyManifests(outDir); err != nil {
		fatal(err.Error())
	}

	fmt.Println()
	fmt.Printf("SELESAI - game siap di: %s\n", outDir)
	fmt.Println("Terimakasih Sudah Order, ditunggu Repeatnya:D")
	fmt.Println(marketURL)
	if *open {
		exec.Command("rundll32", "url.dll,FileProtocolHandler", marketURL).Start()
	}
}
