package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type BrandItem struct {
	Path  string `json:"path"`
	Brand string `json:"brand"`
	Kind  string `json:"kind"`
	Size  int64  `json:"size"`
	Note  string `json:"note"`
}

var brandList = []string{
	"elamigos", "fitgirl", "dodi", "codex", "plaza", "skidrow", "reloaded",
	"prophet", "razor1911", "razor 1911", "cpy", "empress", "goldberg",
	"online-fix", "onlinefix", "steamrip", "igg-games", "gog-games",
	"darksiders", "tenoke", "rune", "hoodlum", "kaos", "xatab",
}

var installerRe = regexp.MustCompile(`(?i)^unins\d{3,}\.(exe|dat)$`)

func matchBrand(s string) string {
	ls := strings.ToLower(s)
	for _, b := range brandList {
		if strings.Contains(ls, b) {
			return b
		}
	}
	return ""
}

func contentBrand(path string, size int64) string {
	if size <= 0 || size > 512*1024 {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return matchBrand(string(b))
}

func scanBranding(root string) ([]BrandItem, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("folder tidak ditemukan: %s", root)
	}
	var items []BrandItem
	err = filepath.Walk(root, func(p string, info os.FileInfo, werr error) error {
		if werr != nil || info.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil || strings.HasPrefix(rel, "_branding-backup") {
			return nil
		}
		name := strings.ToLower(filepath.Base(p))
		ext := strings.ToLower(filepath.Ext(p))
		size := info.Size()
		brand := matchBrand(name)
		kind, note := "", ""
		switch {
		case installerRe.MatchString(name):
			kind, note = "installer", "sisa uninstaller/setup repacker lama"
		case ext == ".nfo" || ext == ".url" || ext == ".lnk" || ext == ".website":
			kind, note = "cosmetic", "file branding/info lama"
		case ext == ".txt" || ext == ".md":
			if brand == "" {
				brand = contentBrand(p, size)
			}
			if brand != "" {
				kind, note = "cosmetic", "readme/info berisi branding lama"
			}
		case ext == ".ini" || ext == ".cfg" || ext == ".xml" || ext == ".json":
			if b := contentBrand(p, size); b != "" {
				brand = b
				kind, note = "manual", "config menyebut nama cracker - cek dulu, jangan hapus asal"
			}
		case (ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".ico" || ext == ".bmp") && brand != "":
			kind, note = "cosmetic", "gambar branding lama"
		case brand != "" && (ext == ".exe" || ext == ".dll"):
			kind, note = "manual", "nama file mengandung brand - bisa jadi komponen crack, hati-hati"
		case brand != "":
			kind = "cosmetic"
		}
		if kind != "" {
			items = append(items, BrandItem{Path: rel, Brand: brand, Kind: kind, Size: size, Note: note})
		}
		return nil
	})
	prio := map[string]int{"cosmetic": 0, "installer": 1, "manual": 2}
	sort.Slice(items, func(i, j int) bool {
		if prio[items[i].Kind] != prio[items[j].Kind] {
			return prio[items[i].Kind] < prio[items[j].Kind]
		}
		return items[i].Path < items[j].Path
	})
	return items, err
}

func copyFileTo(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, cerr := io.Copy(out, in)
	serr := out.Sync()
	out.Close()
	if cerr != nil {
		return cerr
	}
	return serr
}

func applyRebrand(folder string, rels []string) (string, int, error) {
	root, err := filepath.Abs(folder)
	if err != nil {
		return "", 0, err
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return "", 0, fmt.Errorf("folder tidak ditemukan: %s", root)
	}
	backup := filepath.Join(root, "_branding-backup", time.Now().Format("20060102-150405"))
	moved := 0
	for _, rel := range rels {
		p := filepath.Join(root, rel)
		rp, err := filepath.Rel(root, p)
		if err != nil || rp == ".." || strings.HasPrefix(rp, ".."+string(filepath.Separator)) || filepath.IsAbs(rp) {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		dst := filepath.Join(backup, rp)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			continue
		}
		if err := os.Rename(p, dst); err != nil {
			if err := copyFileTo(p, dst); err != nil {
				continue
			}
			os.Remove(p)
		}
		moved++
	}
	txt := fmt.Sprintf("%s\nToko: %s\n", marketName, marketURL)
	os.WriteFile(filepath.Join(root, "JAGOGAMES.txt"), []byte(txt), 0o644)
	os.WriteFile(filepath.Join(root, "JAGOGAMES.url"),
		[]byte("[InternetShortcut]\r\nURL="+marketURL+"\r\n"), 0o644)
	return backup, moved, nil
}
