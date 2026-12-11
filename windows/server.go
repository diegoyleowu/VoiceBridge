//go:build windows

package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/diegoyleowu/VoiceBridge/web"
	qrcode "github.com/skip2/go-qrcode"
)

const port = 48627

// Windows apps where simulated paste makes no sense (desktop shell, lock screen, ...).
var blockedApps = map[string]bool{
	"explorer": true, "voicebridge": true, "searchhost": true, "searchapp": true,
	"startmenuexperiencehost": true, "shellexperiencehost": true, "lockapp": true,
	"logonui": true, "consent": true, "securityhealthsystray": true, "taskmgr": true,
}

type server struct {
	mu sync.Mutex

	key       string
	token     string
	recipient uint32
	deadline  time.Time
	recent    map[string][]byte
	lastWrite time.Time

	ip        string
	lan       *http.Server
	loopback  *http.Server
	configDir string
}

func newServer() *server {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	s := &server{recent: map[string][]byte{}, configDir: filepath.Join(dir, "VoiceBridge")}
	s.key = s.loadKey()
	return s
}

func randomKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *server) keyFile() string { return filepath.Join(s.configDir, "pair.txt") }

func (s *server) loadKey() string {
	if data, err := os.ReadFile(s.keyFile()); err == nil {
		if k := strings.TrimSpace(string(data)); len(k) >= 16 {
			return k
		}
	}
	return s.saveNewKey()
}

func (s *server) saveNewKey() string {
	k := randomKey()
	_ = os.MkdirAll(s.configDir, 0o700)
	_ = os.WriteFile(s.keyFile(), []byte(k), 0o600)
	return k
}

// resetKey invalidates every paired phone.
func (s *server) resetKey() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.key = s.saveNewKey()
	s.token = ""
	s.recent = map[string][]byte{}
}

func (s *server) pairURL() (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ip, s.key
}

// lanAddress picks the private IPv4 address of the most likely Wi-Fi/Ethernet adapter.
func lanAddress() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	best, bestScore := "", -1
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(ifc.Name)
		skip := false
		for _, bad := range []string{"vethernet", "vmware", "virtualbox", "vbox", "wsl", "docker", "tailscale", "hyper-v", "loopback", "bluetooth", "zerotier", "vpn"} {
			if strings.Contains(name, bad) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipn.IP.To4()
			if ip == nil || !ip.IsPrivate() {
				continue
			}
			score := 1
			for _, good := range []string{"wi-fi", "wlan", "wireless", "ethernet", "以太网", "无线"} {
				if strings.Contains(name, good) {
					score = 2
				}
			}
			if score > bestScore {
				best, bestScore = ip.String(), score
			}
		}
	}
	return best
}

// watch keeps the listeners bound to the current LAN address.
func (s *server) watch() {
	for {
		s.rebind()
		time.Sleep(3 * time.Second)
	}
}

func (s *server) rebind() {
	ip := lanAddress()
	s.mu.Lock()
	defer s.mu.Unlock()
	if ip == s.ip && (ip == "" || s.lan != nil) && s.loopback != nil {
		return
	}
	if s.lan != nil {
		_ = s.lan.Close()
		s.lan = nil
	}
	if s.loopback != nil {
		_ = s.loopback.Close()
		s.loopback = nil
	}
	s.ip = ip
	s.loopback = s.listen("127.0.0.1")
	if ip != "" {
		s.lan = s.listen(ip)
	}
}

func (s *server) listen(host string) *http.Server {
	ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", host, port))
	if err != nil {
		return nil
	}
	srv := &http.Server{
		Handler:           http.HandlerFunc(s.handle),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()
	return srv
}

func hardenHeaders(w http.ResponseWriter, contentType string) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
}

func deny(w http.ResponseWriter, code int) {
	w.WriteHeader(code)
}

func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *server) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	ip := s.ip
	s.mu.Unlock()

	local := isLoopback(r) && (r.Host == fmt.Sprintf("127.0.0.1:%d", port) || r.Host == fmt.Sprintf("localhost:%d", port))
	if !local && (ip == "" || r.Host != fmt.Sprintf("%s:%d", ip, port)) {
		deny(w, http.StatusForbidden)
		return
	}
	path := r.URL.Path

	switch {
	case r.Method == http.MethodGet && (path == "/mic.png" || path == "/favicon.ico"):
		hardenHeaders(w, "image/png")
		_, _ = w.Write(web.MicPNG)
	case r.Method == http.MethodGet && (path == "/" || path == "/index.html"):
		hardenHeaders(w, "text/html; charset=utf-8")
		_, _ = w.Write(web.IndexHTML)
	case r.Method == http.MethodGet && path == "/pair" && local:
		s.pairPage(w)
	case r.Method == http.MethodGet && path == "/qr.png" && local:
		s.qrImage(w)
	case r.Method == http.MethodPost && path == "/api":
		s.api(w, r, ip)
	default:
		deny(w, http.StatusForbidden)
	}
}

func (s *server) pairPage(w http.ResponseWriter) {
	ip, _ := s.pairURL()
	hardenHeaders(w, "text/html; charset=utf-8")
	dir := "ltr"
	if uiLang == "ar" {
		dir = "rtl"
	}
	body := fmt.Sprintf(`<!doctype html><html lang="%s" dir="%s"><meta charset="utf-8"><title>VoiceBridge</title>
<body style="font:16px system-ui,sans-serif;text-align:center;margin:40px auto;max-width:480px;color:#102c28;background:#f2f5f3">
<h2>%s</h2>`, uiLang, dir, html.EscapeString(tr("win_title", "Scan with your phone")))
	if ip == "" {
		body += fmt.Sprintf(`<p>%s</p>`, html.EscapeString(tr("no_lan", "Connect to a Wi-Fi / local network first")))
	} else {
		body += fmt.Sprintf(`<p>%s</p>
<img src="/qr.png" width="320" height="320" alt="QR" style="background:#fff;padding:12px;border-radius:16px">
<p>%s</p>
<p style="color:#526661" dir="ltr">http://%s:%d/</p>`,
			html.EscapeString(tr("win_sub", "Put your phone and computer on the same Wi-Fi, then scan")),
			html.EscapeString(tr("win_tip", "Click the target input box on the computer first, then use the mic on your phone keyboard")),
			ip, port)
	}
	body += `<script>setTimeout(()=>location.reload(),5000)</script></body></html>`
	_, _ = w.Write([]byte(body))
}

func (s *server) qrImage(w http.ResponseWriter) {
	ip, key := s.pairURL()
	if ip == "" {
		deny(w, http.StatusNotFound)
		return
	}
	png, err := qrcode.Encode(fmt.Sprintf("http://%s:%d/#%s", ip, port, key), qrcode.Medium, 320)
	if err != nil {
		deny(w, http.StatusInternalServerError)
		return
	}
	hardenHeaders(w, "image/png")
	_, _ = w.Write(png)
}

func (s *server) api(w http.ResponseWriter, r *http.Request, ip string) {
	s.mu.Lock()
	key := s.key
	s.mu.Unlock()

	origin := r.Header.Get("Origin")
	allowedOrigin := origin == "" || origin == fmt.Sprintf("http://%s:%d", ip, port) ||
		origin == fmt.Sprintf("http://127.0.0.1:%d", port)
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Pair")), []byte(key)) != 1 ||
		!allowedOrigin || r.ContentLength <= 0 || r.ContentLength >= 62000 {
		deny(w, http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 62000)
	var args map[string]string
	if err := json.NewDecoder(r.Body).Decode(&args); err != nil {
		deny(w, http.StatusBadRequest)
		return
	}
	out := s.action(args)
	hardenHeaders(w, "application/json; charset=utf-8")
	_, _ = w.Write(out)
}

func jsonBytes(v map[string]any) []byte {
	b, _ := json.Marshal(v)
	return b
}

const shortcutName = "Ctrl+V"

// resp builds an API response. `code` and `arg` let the phone page show the
// message in its own language; `message` is a Chinese fallback.
func resp(code, zh, arg string, extra map[string]any) []byte {
	m := map[string]any{"code": code, "message": zh, "arg": arg, "key": shortcutName}
	for k, v := range extra {
		m[k] = v
	}
	return jsonBytes(m)
}

func (s *server) action(a map[string]string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	pid, target := foreground()
	ready := pid != 0 && target != "" && !blockedApps[strings.ToLower(target)]
	hint := resp("no_autopaste", "当前窗口不支持自动粘贴 · 请按 Ctrl+V", "", map[string]any{"ready": ready, "target": target})
	if ready {
		hint = resp("will_paste", "将粘贴到 "+target+" 当前输入框", target, map[string]any{"ready": ready, "target": target})
	}
	if a["action"] == "status" {
		return hint
	}

	id := a["id"]
	if id == "" || len(id) >= 100 {
		return resp("invalid", "请求无效", "", nil)
	}
	if saved, ok := s.recent[id]; ok {
		return saved
	}
	if a["target"] != target {
		return resp("window_changed", "电脑当前窗口是「"+target+"」，已同步，请再点一次", target, nil)
	}
	gap := 450 * time.Millisecond
	if a["action"] == "send" {
		gap = 150 * time.Millisecond
	}
	if time.Since(s.lastWrite) <= gap {
		return resp("too_fast", "操作太快，请稍等再试", "", nil)
	}

	var result []byte
	switch a["action"] {
	case "paste":
		text := a["text"]
		if text == "" || len(text) > 48000 {
			return resp("split_text", "请分段输入", "", nil)
		}
		if !setClipboard(text) {
			return resp("clipboard_busy", "剪贴板忙，请重试", "", nil)
		}
		s.token = ""
		if ready {
			s.recipient = pid
			s.token = randomKey()
			s.deadline = time.Now().Add(90 * time.Second)
			go func(want uint32) {
				time.Sleep(40 * time.Millisecond)
				if cur, _ := foreground(); cur == want {
					pressPaste()
				}
			}(pid)
		}
		code, msg := "copied", "已复制到电脑，请按 Ctrl+V 粘贴"
		if ready {
			code, msg = "pasted", "已粘贴到 "+target+"，请核对文字"
		}
		result = resp(code, msg, target, map[string]any{"ok": true, "receipt": s.token})
	case "send":
		if !ready || pid != s.recipient || time.Now().After(s.deadline) || s.token == "" || a["receipt"] != s.token {
			return resp("expired", "窗口已切换或操作超时，请在电脑上确认发送", "", nil)
		}
		s.token = ""
		pressEnter()
		result = resp("enter_pressed", "已按回车", "", map[string]any{"ok": true})
	default:
		return resp("bad_action", "无效操作", "", nil)
	}

	s.lastWrite = time.Now()
	if len(s.recent) > 80 {
		s.recent = map[string][]byte{}
	}
	s.recent[id] = result
	return result
}
