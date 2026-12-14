package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const updateRepo = "iAm-182/jago-repack"

type ReleaseInfo struct {
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	Available      bool   `json:"available"`
	ReleaseURL     string `json:"release_url"`
	Notes          string `json:"notes,omitempty"`
	RepackURL      string `json:"repack_url,omitempty"`
	UnpackURL      string `json:"unpack_url,omitempty"`
	ChecksumsURL   string `json:"checksums_url,omitempty"`
	CheckedAt      string `json:"checked_at"`
	Error          string `json:"error,omitempty"`
}

type ghRelease struct {
	TagName    string `json:"tag_name"`
	HTMLURL    string `json:"html_url"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func checkLatest(ctx context.Context) ReleaseInfo {
	info := ReleaseInfo{CurrentVersion: normalizeVer(version), CheckedAt: time.Now().Format("2006-01-02 15:04:05")}
	url := "https://api.github.com/repos/" + updateRepo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		info.Error = err.Error()
		return info
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "JagoRepack/"+info.CurrentVersion)
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		info.Error = "gagal menghubungi GitHub Releases: " + err.Error()
		return info
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		info.LatestVersion = info.CurrentVersion
		info.Error = "belum ada rilis di GitHub"
		return info
	}
	if resp.StatusCode != http.StatusOK {
		info.Error = fmt.Sprintf("GitHub API HTTP %d", resp.StatusCode)
		return info
	}
	var rel ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rel); err != nil {
		info.Error = "invalid GitHub response: " + err.Error()
		return info
	}
	info.LatestVersion = normalizeVer(rel.TagName)
	info.ReleaseURL = rel.HTMLURL
	info.Notes = strings.TrimSpace(rel.Body)
	if len(info.Notes) > 2000 {
		info.Notes = info.Notes[:2000] + "\n..."
	}
	for _, a := range rel.Assets {
		switch strings.ToLower(a.Name) {
		case "jago-repack.exe":
			info.RepackURL = a.BrowserDownloadURL
		case "jago-unpack.exe":
			info.UnpackURL = a.BrowserDownloadURL
		case "checksums.txt":
			info.ChecksumsURL = a.BrowserDownloadURL
		}
	}
	info.Available = CompareVersions(info.LatestVersion, info.CurrentVersion) > 0
	return info
}

func CompareVersions(a, b string) int {
	pa := parseVer(a)
	pb := parseVer(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func normalizeVer(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if i := strings.IndexByte(v, '-'); i > 0 {
		v = v[:i]
	}
	return v
}

func parseVer(v string) [3]int {
	var out [3]int
	parts := strings.Split(normalizeVer(v), ".")
	for i := 0; i < 3 && i < len(parts); i++ {
		out[i], _ = strconv.Atoi(parts[i])
	}
	return out
}

func applyUpdate(ctx context.Context, info ReleaseInfo, exePath string) error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("auto-update binary swap hanya didukung di Windows")
	}
	if !info.Available {
		return fmt.Errorf("sudah menggunakan versi terbaru (%s)", info.CurrentVersion)
	}
	if info.RepackURL == "" {
		return fmt.Errorf("jago-repack.exe tidak ditemukan di rilis %s", info.LatestVersion)
	}
	if info.ChecksumsURL == "" {
		return fmt.Errorf("checksums.txt tidak tersedia pada rilis %s (update dibatalkan demi keamanan)", info.LatestVersion)
	}
	checksums, err := fetchChecksums(ctx, info.ChecksumsURL)
	if err != nil {
		return fmt.Errorf("gagal mengunduh checksums.txt: %w", err)
	}
	expected := checksums["jago-repack.exe"]
	if expected == "" {
		return fmt.Errorf("checksum SHA-256 untuk jago-repack.exe tidak ada di checksums.txt")
	}
	if err := downloadAndSwapPE(ctx, info.RepackURL, exePath, expected); err != nil {
		return err
	}
	if info.UnpackURL != "" {
		if ck := checksums["jago-unpack.exe"]; ck != "" {
			base := filepath.Dir(exePath)
			for _, cand := range []string{
				filepath.Join(base, "jago-unpack.exe"),
				filepath.Join(base, "unpack", "jago-unpack.exe"),
				filepath.Join(base, "..", "unpack", "jago-unpack.exe"),
			} {
				if _, err := os.Stat(cand); err == nil {
					_ = downloadAndSwapPE(ctx, info.UnpackURL, cand, ck)
					break
				}
			}
		}
	}
	return nil
}

func fetchVerified(ctx context.Context, url, tmpPath, expectedSHA string) error {
	_ = os.Remove(tmpPath)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "JagoRepack-Updater")
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download gagal: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download HTTP %d", resp.StatusCode)
	}

	out, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(resp.Body, 128<<20))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return closeErr
	}

	gotSHA := hex.EncodeToString(h.Sum(nil))
	if expectedSHA != "" && !strings.EqualFold(gotSHA, expectedSHA) {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("verifikasi SHA-256 GAGAL (diharapkan %s, didapat %s)", expectedSHA[:12], gotSHA[:12])
	}
	if !hasValidPE(tmpPath) {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("file yang diunduh bukan executable Windows (PE) yang valid")
	}
	return nil
}

func downloadToFile(ctx context.Context, url, dstPath, expectedSHA string) error {
	tmpPath := dstPath + ".tmp"
	if err := fetchVerified(ctx, url, tmpPath, expectedSHA); err != nil {
		return err
	}
	return os.Rename(tmpPath, dstPath)
}

func downloadAndSwapPE(ctx context.Context, url, dstPath, expectedSHA string) error {
	tmpPath := dstPath + ".new"
	if err := fetchVerified(ctx, url, tmpPath, expectedSHA); err != nil {
		return err
	}

	oldPath := dstPath + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(dstPath, oldPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("gagal mengganti binary berjalan: %w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Rename(oldPath, dstPath)
		_ = os.Remove(tmpPath)
		return fmt.Errorf("gagal memasang binary baru: %w", err)
	}
	return nil
}

func hasValidPE(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	magic := make([]byte, 2)
	if _, err := io.ReadFull(f, magic); err != nil {
		return false
	}
	return magic[0] == 'M' && magic[1] == 'Z'
}

func fetchChecksums(ctx context.Context, url string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "JagoRepack-Updater")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, err
	}
	return parseChecksums(string(body)), nil
}

func parseChecksums(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(fields[0])
		if len(hash) != 64 {
			continue
		}
		rawName := strings.ReplaceAll(strings.TrimPrefix(fields[1], "*"), "\\", "/")
		if idx := strings.LastIndexByte(rawName, '/'); idx >= 0 {
			rawName = rawName[idx+1:]
		}
		out[strings.ToLower(rawName)] = hash
	}
	return out
}

func cleanupOldBinary(exePath string) {
	if exePath == "" {
		return
	}
	_ = os.Remove(exePath + ".old")
	_ = os.Remove(exePath + ".new")
}
