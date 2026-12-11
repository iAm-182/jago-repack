package main

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"flag"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

var (
	numRe  = regexp.MustCompile(`^(.+)\.(\d{3})$`)
	zRe    = regexp.MustCompile(`(?i)^(.+)\.z(\d{2})$`)
	partRe = regexp.MustCompile(`(?i)^(.+)\.part(\d+)\.rar$`)
	rRe    = regexp.MustCompile(`(?i)^(.+)\.r(\d{2})$`)
	mfRe   = regexp.MustCompile(`(?i)^(SHA1|SHA256|MD5)\((.+?)\)\s*=\s*([0-9a-fA-F]+)`)
)

type partSet struct {
	main    string
	parts   []string
	missing []string
	scheme  string
}

func buildNumbered(join func(string) string, names []string, prefix string, digits, startAt int, main, scheme string, addMain bool) *partSet {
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
		if _, err := os.Stat(main); err == nil {
			parts = append(parts, main)
		} else {
			missing = append(missing, filepath.Base(main))
		}
	}
	return &partSet{main: main, parts: parts, missing: missing, scheme: scheme}
}

func discover(input string) (*partSet, error) {
	input, err := filepath.Abs(input)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(input)
	if err != nil || st.IsDir() {
		return nil, fmt.Errorf("part not found: %s", input)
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
			main := join(prefix + ".001")
			return buildNumbered(join, names, prefix+".", 3, 1, main, "numbered volumes (.001, .002, ...)", false), nil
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
		return &partSet{main: join(fmt.Sprintf("%s.part1.rar", prefix)), parts: parts, missing: missing, scheme: "rar parts (.partN.rar)"}, nil
	}
	if m := rRe.FindStringSubmatch(name); m != nil {
		prefix := m[1]
		return buildNumbered(join, names, prefix+".r", 2, 0, join(prefix+".rar"), "old rar (.rar + .r00..)", true), nil
	}
	if strings.HasSuffix(strings.ToLower(name), ".rar") {
		prefix := name[:len(name)-4]
		if _, err := os.Stat(join(prefix + ".r00")); err == nil {
			return buildNumbered(join, names, prefix+".r", 2, 0, input, "old rar (.rar + .r00..)", true), nil
		}
	}
	return &partSet{main: input, parts: []string{input}, scheme: "single file"}, nil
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

func (ps *partSet) report() int64 {
	var total, max int64
	sizes := make([]int64, len(ps.parts))
	for i, p := range ps.parts {
		if st, err := os.Stat(p); err == nil {
			sizes[i] = st.Size()
		}
		total += sizes[i]
		if sizes[i] > max {
			max = sizes[i]
		}
	}
	fmt.Printf("      scheme : %s\n", ps.scheme)
	fmt.Printf("      parts  : %d, total %s\n", len(ps.parts), human(total))
	for i := 0; i < len(sizes)-1; i++ {
		if sizes[i] != max {
			fmt.Printf("      WARN   : %s is %s (expected %s) - possibly truncated\n",
				filepath.Base(ps.parts[i]), human(sizes[i]), human(max))
		}
	}
	return total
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
	return "", fmt.Errorf("7-Zip not found: install 7-Zip or put 7z in PATH")
}

func run7z(sz string, args []string, dir string, quiet bool) error {
	cmd := exec.Command(sz, args...)
	cmd.Dir = dir
	if !quiet {
		fmt.Printf("+ %s %s\n", filepath.Base(sz), strings.Join(args, " "))
		fmt.Println()
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	if err != nil {
		fmt.Println(buf.String())
	}
	return err
}

func genPassword(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func copyClipboard(s string) bool {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("cmd", "/c", "clip")
	case "darwin":
		cmd = exec.Command("pbcopy")
	default:
		cmd = exec.Command("xclip", "-selection", "clipboard")
	}
	cmd.Stdin = strings.NewReader(s)
	return cmd.Run() == nil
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
		return "", fmt.Errorf("unsupported algorithm %s", algo)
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
		fmt.Println("      no .mf manifest found - skipping hash verification")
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
				fmt.Printf("      MISSING  %s\n", fname)
				bad++
				continue
			}
			checked++
			if got != want {
				fmt.Printf("      MISMATCH %s (want %s got %s)\n", fname, want, got)
				bad++
			} else {
				fmt.Printf("      OK       %s (%s)\n", fname, strings.ToUpper(algo))
			}
		}
		f.Close()
	}
	if bad > 0 {
		return fmt.Errorf("%d manifest check(s) FAILED - archive content is corrupt", bad)
	}
	fmt.Printf("      manifest verified: %d file(s) OK\n", checked)
	return nil
}

func main() {
	partsFlag := flag.String("parts", "", "any part of the set (or a single archive)")
	oldpass := flag.String("oldpass", "", "password of the original archive")
	out := flag.String("out", "", "output archive path")
	newpass := flag.String("newpass", "", "use this password instead of generating one")
	asZip := flag.Bool("zip", false, "write an AES-256 .zip instead of .7z")
	split := flag.String("split", "", "split output into volumes, e.g. 2g / 500m")
	tmpdir := flag.String("tmpdir", "", "extract here (needs space for the extracted size)")
	noClip := flag.Bool("no-clip", false, "do not copy the password to the clipboard")
	skipTest := flag.Bool("skip-test", false, "skip the pre-extraction 7z CRC test")
	keepTemp := flag.Bool("keep-temp", false, "keep extracted files")
	flag.Parse()
	if *partsFlag == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}

	fail := func(format string, a ...any) {
		fmt.Fprintf(os.Stderr, "error: "+format+"\n", a...)
		os.Exit(1)
	}

	sz, err := find7z()
	if err != nil {
		fail("%v", err)
	}

	fmt.Println("[1/5] checking the part set ...")
	ps, err := discover(*partsFlag)
	if err != nil {
		fail("%v", err)
	}
	total := ps.report()
	if len(ps.missing) > 0 {
		fail("MISSING parts: %s - download them all before repacking", strings.Join(ps.missing, ", "))
	}
	outAbs, err := filepath.Abs(*out)
	if err != nil {
		fail("%v", err)
	}
	if err := os.MkdirAll(filepath.Dir(outAbs), 0o755); err != nil {
		fail("%v", err)
	}

	np := *newpass
	if np == "" {
		if np, err = genPassword(18); err != nil {
			fail("%v", err)
		}
	}

	if !*skipTest {
		fmt.Println("[2/5] testing the whole archive (CRC across all parts) ...")
		t := []string{"t", ps.main, "-y"}
		if *oldpass != "" {
			t = append(t, "-p"+*oldpass)
		}
		if err := run7z(sz, t, "", false); err != nil {
			fail("archive test FAILED - a part is corrupt/truncated or the password is wrong (total parts size %s)", human(total))
		}
	} else {
		fmt.Println("[2/5] test skipped")
	}

	work, err := os.MkdirTemp(*tmpdir, "repack-")
	if err != nil {
		fail("%v", err)
	}
	if !*keepTemp {
		defer os.RemoveAll(work)
	}

	fmt.Println("[3/5] extracting ...")
	x := []string{"x", ps.main, "-o" + work, "-y"}
	if *oldpass != "" {
		x = append(x, "-p"+*oldpass)
	}
	if err := run7z(sz, x, "", false); err != nil {
		fail("extraction failed")
	}

	fmt.Println("[4/5] verifying content hashes ...")
	if err := verifyManifests(work); err != nil {
		fail("%v", err)
	}

	fmt.Println("[5/5] repacking with a fresh password ...")
	var pack []string
	if *asZip {
		pack = []string{"a", "-tzip", "-mem=AES256", "-p" + np, "-mx=1", "-y"}
	} else {
		pack = []string{"a", "-t7z", "-mhe=on", "-p" + np, "-mx=1", "-y"}
	}
	if *split != "" {
		pack = append(pack, "-v"+*split)
	}
	pack = append(pack, outAbs, "*")
	if err := run7z(sz, pack, work, false); err != nil {
		fail("repack failed")
	}
	target := outAbs
	if *split != "" {
		target = outAbs + ".001"
	}
	if err := run7z(sz, []string{"t", "-p" + np, target}, "", true); err != nil {
		fail("verification of the new archive failed")
	}

	fmt.Println()
	fmt.Println("=== DONE ===")
	vol := ""
	if *split != "" {
		vol = " (+ volumes .001, .002, ...)"
	}
	fmt.Printf("archive : %s%s\n", outAbs, vol)
	fmt.Printf("password: %s\n", np)
	if !*noClip && copyClipboard(np) {
		fmt.Println("password copied to clipboard")
	}
}
