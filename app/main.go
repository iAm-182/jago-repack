package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	webview2 "github.com/jchv/go-webview2"
)

//go:embed ui
var uiFS embed.FS

var (
	jobsMu  sync.Mutex
	jobs    = map[string]*Job{}
	updMu   sync.Mutex
	version = "dev"
)

type Config struct {
	LastFolder    string `json:"lastFolder"`
	LastOutDir    string `json:"lastOutDir"`
	LastFormat    string `json:"lastFormat"`
	LastSplitMode string `json:"lastSplitMode"`
	LastSplitSize string `json:"lastSplitSize"`
	LastPartCount int    `json:"lastPartCount"`
	LastTmpDir     string `json:"lastTmpDir"`
	LastOnetime    bool   `json:"lastOnetime"`
	LastRecipient  string `json:"lastRecipient"`
	LastFolderMode bool   `json:"lastFolderMode"`
	OneTimeURL     string `json:"oneTimeURL"`
	OneTimeKey     string `json:"oneTimeKey"`
}

func appDataDir() string {
	d := os.Getenv("APPDATA")
	if d == "" {
		d = os.TempDir()
	}
	dir := filepath.Join(d, "JagoRepack")
	if _, err := os.Stat(dir); err != nil {
		old := filepath.Join(d, "OVARepack")
		if _, err := os.Stat(old); err == nil {
			os.Rename(old, dir)
		}
	}
	return dir
}

func configPath() string { return filepath.Join(appDataDir(), "config.json") }

func loadConfig() Config {
	var c Config
	if b, err := os.ReadFile(configPath()); err == nil {
		json.Unmarshal(b, &c)
	}
	return c
}

func saveConfig(c Config) {
	os.MkdirAll(appDataDir(), 0o755)
	b, _ := json.MarshalIndent(c, "", "  ")
	os.WriteFile(configPath(), b, 0o644)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func recordRecipient(rec map[string]string) {
	os.MkdirAll(appDataDir(), 0o755)
	f, err := os.OpenFile(filepath.Join(appDataDir(), "recipients.jsonl"),
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(rec)
	f.Write(append(b, '\n'))
}

func folderDialog() string {
	ps := `Add-Type -AssemblyName System.Windows.Forms; ` +
		`$d = New-Object System.Windows.Forms.FolderBrowserDialog; ` +
		`$d.Description = 'Pilih folder'; ` +
		`if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { Write-Output $d.SelectedPath }`
	cmd := exec.Command("powershell", "-NoProfile", "-STA", "-Command", ps)
	hideWindow(cmd)
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}

func handleFolderDialog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"path": folderDialog()})
}

func handleScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder string `json:"folder"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if req.Folder == "" {
		writeJSON(w, map[string]any{"sets": []any{}, "error": "folder kosong"})
		return
	}
	sets, err := discoverFolder(req.Folder)
	if err != nil {
		writeJSON(w, map[string]any{"sets": []any{}, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"sets": sets})
}

func handleStart(w http.ResponseWriter, r *http.Request) {
	var cfg JobConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	if cfg.Main == "" {
		writeJSON(w, map[string]string{"error": "pilih sumber dulu"})
		return
	}
	job := newJob(cfg)
	jobsMu.Lock()
	jobs[job.ID] = job
	jobsMu.Unlock()
	go job.Run()
	writeJSON(w, map[string]string{"id": job.ID})
}

func handleEvents(w http.ResponseWriter, r *http.Request) {
	jobsMu.Lock()
	job := jobs[r.URL.Query().Get("id")]
	jobsMu.Unlock()
	if job == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming tidak didukung", 500)
		return
	}
	ch, unsub := job.Subscribe()
	defer unsub()
	for ev := range ch {
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
	}
}

func handleCancel(w http.ResponseWriter, r *http.Request) {
	jobsMu.Lock()
	job := jobs[r.URL.Query().Get("id")]
	jobsMu.Unlock()
	if job != nil {
		job.Cancel()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func handleVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"version": version})
}

func handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, checkLatest(r.Context()))
}

func handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if !updMu.TryLock() {
		writeJSON(w, map[string]any{"ok": false, "message": "update sedang berjalan"})
		return
	}
	defer updMu.Unlock()
	exe, err := os.Executable()
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	info := checkLatest(r.Context())
	if info.Error != "" {
		writeJSON(w, map[string]any{"ok": false, "message": info.Error})
		return
	}
	if !info.Available {
		writeJSON(w, map[string]any{"ok": false, "message": "sudah versi terbaru (" + info.CurrentVersion + ")"})
		return
	}
	if err := applyUpdate(r.Context(), info, exe); err != nil {
		writeJSON(w, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": "Update v" + info.LatestVersion + " terpasang. Tutup lalu buka lagi JagoRepack."})
}

func handleOneTimeLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Secret string `json:"secret"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Secret == "" {
		writeJSON(w, map[string]any{"ok": false, "message": "password kosong"})
		return
	}
	cfg := loadConfig()
	if cfg.OneTimeURL == "" || cfg.OneTimeKey == "" {
		writeJSON(w, map[string]any{"ok": false, "message": "isi URL worker dan admin key one-time dulu"})
		return
	}
	body, _ := json.Marshal(map[string]string{"secret": req.Secret})
	hr, err := http.NewRequest(http.MethodPost, strings.TrimRight(cfg.OneTimeURL, "/")+"/api/create", bytes.NewReader(body))
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("x-admin-key", cfg.OneTimeKey)
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(hr)
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "message": "gagal hubungi worker: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	var out struct {
		URL   string `json:"url"`
		Error string `json:"error"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != http.StatusOK || out.URL == "" {
		writeJSON(w, map[string]any{"ok": false, "message": "worker: " + out.Error})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "url": out.URL})
}

func handleRebrandPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder string `json:"folder"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Folder == "" {
		writeJSON(w, map[string]any{"ok": false, "message": "folder kosong"})
		return
	}
	items, err := scanBranding(req.Folder)
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "items": items})
}

func handleRebrandApply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder string   `json:"folder"`
		Paths  []string `json:"paths"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Folder == "" {
		writeJSON(w, map[string]any{"ok": false, "message": "folder kosong"})
		return
	}
	backup, moved, err := applyRebrand(req.Folder, req.Paths)
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "moved": moved, "backup": backup})
}

func handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var c Config
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		saveConfig(c)
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	writeJSON(w, loadConfig())
}

func openBrowserApp(url string) {
	for _, exe := range []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	} {
		if _, err := os.Stat(exe); err == nil {
			cmd := exec.Command(exe, "--app="+url, "--window-size=1180,860")
			cmd.Start()
			select {}
		}
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	cmd.Start()
	select {}
}

func main() {
	browserMode := flag.Bool("browser", false, "paksa buka UI di jendela Edge app mode")
	headless := flag.Bool("headless", false, "jalankan server saja tanpa jendela (untuk testing)")
	showVersion := flag.Bool("version", false, "cetak versi lalu keluar")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if exe, err := os.Executable(); err == nil {
		cleanupOldBinary(exe)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	url := fmt.Sprintf("http://127.0.0.1:%d", port)

	sub, _ := fs.Sub(uiFS, "ui")
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServerFS(sub))
	mux.HandleFunc("/api/dialog/folder", handleFolderDialog)
	mux.HandleFunc("/api/scan", handleScan)
	mux.HandleFunc("/api/start", handleStart)
	mux.HandleFunc("/api/events", handleEvents)
	mux.HandleFunc("/api/cancel", handleCancel)
	mux.HandleFunc("/api/config", handleConfig)
	mux.HandleFunc("/api/version", handleVersion)
	mux.HandleFunc("/api/update/check", handleUpdateCheck)
	mux.HandleFunc("/api/update/apply", handleUpdateApply)
	mux.HandleFunc("/api/onetimelink", handleOneTimeLink)
	mux.HandleFunc("/api/rebrand/preview", handleRebrandPreview)
	mux.HandleFunc("/api/rebrand/apply", handleRebrandApply)
	go http.Serve(ln, mux)

	if *headless {
		fmt.Println("listening:", url)
		select {}
	}

	if !*browserMode {
		if w := webview2.NewWithOptions(webview2.WebViewOptions{
			Debug: false,
			WindowOptions: webview2.WindowOptions{
				Title:  "JagoRepack",
				Width:  1180,
				Height: 860,
				Center: true,
				IconId: 1,
			},
		}); w != nil {
			w.Navigate(url)
			w.Run()
			w.Destroy()
			return
		}
	}
	openBrowserApp(url)
}
