//go:build windows

// Telegram Safe Control (PC client)
//
// Sirf exe run karna hai. Is exe me koi Telegram token, chat ID ya
// pairing code nahi hai: exe relay server se connect hota hai, aur
// relay (jiske paas bot token server-side hota hai) Telegram commands
// ko connected PCs tak bhejta hai. Sirf read-only status replies jate
// hain (/status, /ping, /help relay par handle hote hain). Koi PC
// control action, screenshot, keylog, file access ya hidden mode nahi
// hai. Window visible rehti hai; band karte hi PC disconnect ho jata
// hai. Har action window me aur control.log me log hota hai.
package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/gorilla/websocket"
)

// Build time par GitHub Actions RELAY_URL variable se set hota hai.
var defaultRelayURL string

// Build time par GitHub Actions DEVICE_SECRET secret se set hota hai.
// Relay sirf sahi secret wale PC ko accept karta hai aur har request
// HMAC signature se verify hoti hai.
var defaultDeviceSecret string

func signMessage(m wsMessage) string {
	if defaultDeviceSecret == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(defaultDeviceSecret))
	mac.Write([]byte(m.Type + "|" + m.RequestID + "|" + m.Text))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyMessage(m wsMessage) bool {
	if defaultDeviceSecret == "" {
		return true
	}
	return hmac.Equal([]byte(signMessage(m)), []byte(m.Sig))
}

const appVersion = "2.0.4"

type Config struct {
	RelayURL   string `json:"relay_url"`
	DeviceID   string `json:"device_id"`
	PrivateKey string `json:"private_key,omitempty"`
	Nickname   string `json:"nickname,omitempty"`
}

type wsMessage struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id,omitempty"`
	DeviceID  string `json:"device_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Nickname  string `json:"nickname,omitempty"`
	PublicKey string `json:"public_key,omitempty"`
	Version   string `json:"version,omitempty"`
	Text      string `json:"text,omitempty"`
	Sig       string `json:"sig,omitempty"`
}

var (
	cfg          Config
	configPath   string
	exeDir       string
	dataDir      string
	devicePub    ed25519.PublicKey
	devicePriv   ed25519.PrivateKey
	hostname     string
	user32       = syscall.NewLazyDLL("user32.dll")
	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	procMsgBox   = user32.NewProc("MessageBoxW")
	procTick64   = kernel32.NewProc("GetTickCount64")
	procMemStat  = kernel32.NewProc("GlobalMemoryStatusEx")
	procPower    = kernel32.NewProc("GetSystemPowerStatus")
	procConTitle = kernel32.NewProc("SetConsoleTitleW")
	procDiskFree = kernel32.NewProc("GetDiskFreeSpaceExW")
	procSysTimes = kernel32.NewProc("GetSystemTimes")
)

const (
	mbOK            = 0x00000000
	mbIconError     = 0x00000010
	mbTopMost       = 0x00040000
	mbSetForeground = 0x00010000
)

func utf16Ptr(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("Telegram Safe Control")
	}
	return p
}

func messageBox(text, title string, flags uintptr) uintptr {
	ret, _, _ := procMsgBox.Call(0, uintptr(unsafe.Pointer(utf16Ptr(text))), uintptr(unsafe.Pointer(utf16Ptr(title))), flags)
	return ret
}

func pauseAndExit(msg string) {
	log.Print(msg)
	messageBox(msg, "Telegram Safe Control", mbOK|mbIconError|mbTopMost|mbSetForeground)
	fmt.Println("\nBand karne ke liye Enter dabao...")
	fmt.Scanln()
	os.Exit(1)
}

func saveConfig() error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath, append(data, '\n'), 0o600)
}

func normalizeRelayURL(input string) (string, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return "", fmt.Errorf("khali URL")
	}
	if strings.HasPrefix(s, "https://") {
		s = "wss://" + strings.TrimPrefix(s, "https://")
	} else if strings.HasPrefix(s, "http://") {
		s = "ws://" + strings.TrimPrefix(s, "http://")
	} else if !strings.HasPrefix(s, "ws://") && !strings.HasPrefix(s, "wss://") {
		s = "wss://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("galat URL")
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/ws/device"
	}
	return u.String(), nil
}

func promptRelayURL() {
	fmt.Println("Relay server ka URL paste karke Enter dabao (jaise https://tumhara-relay.onrender.com):")
	reader := bufio.NewReader(os.Stdin)
	line, _ := reader.ReadString('\n')
	normalized, err := normalizeRelayURL(line)
	if err != nil {
		pauseAndExit("Relay URL galat hai. Exe dobara chalakar sahi URL paste karo.")
	}
	cfg.RelayURL = normalized
	if err := saveConfig(); err != nil {
		pauseAndExit("Relay URL save nahi ho paya: " + err.Error())
	}
	fmt.Println("Relay URL save ho gaya.")
}

func loadConfig() {
	exe, err := os.Executable()
	if err != nil {
		pauseAndExit("Exe path nahi mila.")
	}
	exeDir = filepath.Dir(exe)
	dataDir = exeDir
	configPath = filepath.Join(dataDir, "config.json")
	data, err := os.ReadFile(configPath)
	if err == nil {
		if err := json.Unmarshal(data, &cfg); err != nil {
			pauseAndExit("config.json galat hai. config.json delete karke exe dobara chalao.\n\n" + err.Error())
		}
	}
	if strings.TrimSpace(cfg.RelayURL) == "" {
		cfg.RelayURL = defaultRelayURL
	}
	if strings.TrimSpace(cfg.RelayURL) == "" {
		promptRelayURL()
	} else if normalized, err := normalizeRelayURL(cfg.RelayURL); err == nil {
		cfg.RelayURL = normalized
	}
	if cfg.PrivateKey != "" {
		if raw, err := base64.StdEncoding.DecodeString(cfg.PrivateKey); err == nil && len(raw) == ed25519.PrivateKeySize {
			devicePriv = ed25519.PrivateKey(raw)
			devicePub = devicePriv.Public().(ed25519.PublicKey)
		}
	}
	if devicePriv == nil {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			pauseAndExit("Device key nahi ban payi.")
		}
		devicePub, devicePriv = pub, priv
		cfg.PrivateKey = base64.StdEncoding.EncodeToString(priv)
	}
	// DeviceID public key se banta hai: bina private key ke koi
	// dusra PC is DeviceID ko spoof nahi kar sakta.
	idHash := sha256.Sum256(devicePub)
	cfg.DeviceID = hex.EncodeToString(idHash[:])[:32]
	if err := saveConfig(); err != nil {
		pauseAndExit("config.json save nahi ho paya: " + err.Error())
	}
	hostname, _ = os.Hostname()
	if hostname == "" {
		hostname = "PC"
	}
}

func setupLogging() {
	logPath := filepath.Join(dataDir, "control.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		log.SetOutput(io.MultiWriter(os.Stdout, f))
	} else {
		log.SetOutput(os.Stdout)
	}
	log.SetFlags(log.LstdFlags)
	procConTitle.Call(uintptr(unsafe.Pointer(utf16Ptr("Telegram Safe Control - visible window, band karne ke liye window close karo"))))
}

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

func displayName() string {
	if strings.TrimSpace(cfg.Nickname) != "" {
		return cfg.Nickname
	}
	return hostname
}

func batteryInfo() (pct int, onAC bool, ok bool) {
	var ps systemPowerStatus
	if r, _, _ := procPower.Call(uintptr(unsafe.Pointer(&ps))); r == 0 || ps.BatteryLifePercent == 255 {
		return 0, false, false
	}
	return int(ps.BatteryLifePercent), ps.ACLineStatus == 1, true
}

type fileTime struct {
	Low  uint32
	High uint32
}

func (f fileTime) value() uint64 {
	return uint64(f.High)<<32 | uint64(f.Low)
}

func cpuUsage() (int, bool) {
	sample := func() (idle, total uint64, ok bool) {
		var idleT, kernelT, userT fileTime
		r, _, _ := procSysTimes.Call(uintptr(unsafe.Pointer(&idleT)), uintptr(unsafe.Pointer(&kernelT)), uintptr(unsafe.Pointer(&userT)))
		if r == 0 {
			return 0, 0, false
		}
		return idleT.value(), kernelT.value() + userT.value(), true
	}
	idle1, total1, ok1 := sample()
	if !ok1 {
		return 0, false
	}
	time.Sleep(500 * time.Millisecond)
	idle2, total2, ok2 := sample()
	if !ok2 || total2 <= total1 {
		return 0, false
	}
	usage := 100 - int((idle2-idle1)*100/(total2-total1))
	if usage < 0 {
		usage = 0
	}
	if usage > 100 {
		usage = 100
	}
	return usage, true
}

func diskLine() string {
	root := filepath.VolumeName(exeDir) + "\\"
	var freeAvail, total, totalFree uint64
	r, _, _ := procDiskFree.Call(uintptr(unsafe.Pointer(utf16Ptr(root))),
		uintptr(unsafe.Pointer(&freeAvail)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&totalFree)))
	if r == 0 || total == 0 {
		return "Disk: pata nahi"
	}
	return fmt.Sprintf("Disk: %.1f GB free / %.1f GB", float64(freeAvail)/1e9, float64(total)/1e9)
}

func statusText() string {
	tick, _, _ := procTick64.Call()
	uptime := time.Duration(tick) * time.Millisecond
	var mem memoryStatusEx
	mem.Length = uint32(unsafe.Sizeof(mem))
	memLine := "RAM: pata nahi"
	if r, _, _ := procMemStat.Call(uintptr(unsafe.Pointer(&mem))); r != 0 && mem.TotalPhys > 0 {
		used := mem.TotalPhys - mem.AvailPhys
		memLine = fmt.Sprintf("RAM: %.1f / %.1f GB used (%d%%)", float64(used)/1e9, float64(mem.TotalPhys)/1e9, mem.MemoryLoad)
	}
	cpuLine := "CPU: pata nahi"
	if usage, ok := cpuUsage(); ok {
		cpuLine = fmt.Sprintf("CPU: %d%%", usage)
	}
	battLine := "Battery: pata nahi (desktop ho sakta hai)"
	if pct, onAC, ok := batteryInfo(); ok {
		ac := "battery par"
		if onAC {
			ac = "charging/AC par"
		}
		battLine = fmt.Sprintf("Battery: %d%% (%s)", pct, ac)
	}
	pcLine := displayName()
	if pcLine != hostname {
		pcLine = fmt.Sprintf("%s (%s)", pcLine, hostname)
	}
	return fmt.Sprintf("PC online hai.\nPC: %s\nVersion: %s\nTime: %s\nUptime: %s\n%s\n%s\n%s\n%s",
		pcLine, appVersion, time.Now().Format("2006-01-02 15:04:05"), uptime.Round(time.Minute), memLine, cpuLine, diskLine(), battLine)
}

func connectOnce() error {
	header := http.Header{}
	header.Set("X-Device-ID", cfg.DeviceID)
	header.Set("X-Device-Name", hostname)
	if defaultDeviceSecret != "" {
		header.Set("X-Device-Secret", defaultDeviceSecret)
	}
	conn, _, err := websocket.DefaultDialer.Dial(cfg.RelayURL, header)
	if err != nil {
		return err
	}
	defer conn.Close()
	var writeMu sync.Mutex
	writeJSON := func(m wsMessage) error {
		m.Sig = signMessage(m)
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteJSON(m)
	}
	if err := writeJSON(wsMessage{Type: "register", DeviceID: cfg.DeviceID, Name: hostname, Nickname: cfg.Nickname, PublicKey: base64.StdEncoding.EncodeToString(devicePub), Version: appVersion}); err != nil {
		return err
	}
	conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var challenge wsMessage
	if err := conn.ReadJSON(&challenge); err != nil {
		return err
	}
	if challenge.Type != "challenge" || !verifyMessage(challenge) {
		return fmt.Errorf("relay challenge galat hai")
	}
	nonce, err := base64.StdEncoding.DecodeString(challenge.Text)
	if err != nil {
		return fmt.Errorf("relay challenge galat hai")
	}
	sig := ed25519.Sign(devicePriv, nonce)
	if err := writeJSON(wsMessage{Type: "auth", Text: base64.StdEncoding.EncodeToString(sig)}); err != nil {
		return err
	}
	var authOK wsMessage
	if err := conn.ReadJSON(&authOK); err != nil {
		return err
	}
	if authOK.Type != "auth_ok" || !verifyMessage(authOK) {
		return fmt.Errorf("device authentication fail ho gaya")
	}
	conn.SetReadDeadline(time.Time{})
	log.Printf("Relay se connect ho gaya. PC name: %s", hostname)
	log.Printf("Telegram par bot ko /start bhejo, phir /status se status dekho.")
	done := make(chan struct{})
	defer close(done)
	go func() {
		alerted := false
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				pct, onAC, ok := batteryInfo()
				if !ok {
					continue
				}
				if onAC || pct > 25 {
					alerted = false
					continue
				}
				if pct <= 20 && !alerted {
					alerted = true
					log.Printf("Battery low alert bheja: %d%%", pct)
					writeJSON(wsMessage{Type: "alert", Text: fmt.Sprintf("Battery low: %s par battery %d%% hai, charger laga do.", displayName(), pct)})
				}
			}
		}
	}()
	for {
		var msg wsMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return err
		}
		if !verifyMessage(msg) {
			log.Printf("Galat secret wali request ignore ki: %s", msg.Type)
			continue
		}
		switch msg.Type {
		case "revoked":
			pub, priv, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				return err
			}
			devicePub, devicePriv = pub, priv
			cfg.PrivateKey = base64.StdEncoding.EncodeToString(priv)
			idHash := sha256.Sum256(devicePub)
			cfg.DeviceID = hex.EncodeToString(idHash[:])[:32]
			if err := saveConfig(); err != nil {
				log.Printf("Nayi device key save nahi ho payi: %v", err)
			}
			log.Printf("Device revoke ho gaya. Nayi key se dobara pair ho raha hu.")
			return fmt.Errorf("revoked")
		case "status_request":
			log.Printf("Status request aayi")
			if err := writeJSON(wsMessage{Type: "status", RequestID: msg.RequestID, Text: statusText()}); err != nil {
				return err
			}
		case "ping":
			if err := writeJSON(wsMessage{Type: "pong", RequestID: msg.RequestID, Text: "Pong. " + displayName() + " online hai."}); err != nil {
				return err
			}
		case "set_nickname":
			nick := strings.TrimSpace(msg.Text)
			if len(nick) > 40 {
				nick = nick[:40]
			}
			cfg.Nickname = nick
			if err := saveConfig(); err != nil {
				log.Printf("Nickname save nahi ho paya: %v", err)
			} else {
				log.Printf("Nickname set ho gaya: %s", nick)
			}
			if err := writeJSON(wsMessage{Type: "nickname_set", RequestID: msg.RequestID, Text: displayName()}); err != nil {
				return err
			}
		}
	}
}

func versionNewer(latest, current string) bool {
	parse := func(v string) []int {
		parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
		out := make([]int, 3)
		for i := 0; i < len(parts) && i < 3; i++ {
			out[i], _ = strconv.Atoi(parts[i])
		}
		return out
	}
	l, c := parse(latest), parse(current)
	for i := 0; i < 3; i++ {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// Runtime auto-update: relay se latest version puchta hai. Naya version
// ho to Setup relay se download karke SHA256 verify karta hai, phir
// silent install karke khud band ho jata hai taaki naya version chale.
func checkUpdate() {
	u, err := url.Parse(cfg.RelayURL)
	if err != nil || u.Host == "" {
		return
	}
	scheme := "https"
	if u.Scheme == "ws" {
		scheme = "http"
	}
	base := scheme + "://" + u.Host
	client := &http.Client{Timeout: 120 * time.Second}
	getText := func(path string) (string, bool) {
		resp, err := client.Get(base + path)
		if err != nil {
			return "", false
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", false
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
		if err != nil {
			return "", false
		}
		return strings.TrimSpace(string(body)), true
	}
	latest, ok := getText("/version")
	if !ok || !versionNewer(latest, appVersion) {
		return
	}
	wantHash, ok := getText("/update/sha256")
	if !ok || wantHash == "" {
		log.Printf("Naya version %s available hai, lekin update verify nahi ho paya.", latest)
		return
	}
	log.Printf("Naya version %s mil gaya. Update download kar raha hu...", latest)
	resp, err := client.Get(base + "/update/setup.exe")
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		log.Printf("Update download nahi ho paya.")
		return
	}
	defer resp.Body.Close()
	setupPath := filepath.Join(os.TempDir(), "TelegramSafeControl-Setup-"+latest+".exe")
	f, err := os.Create(setupPath)
	if err != nil {
		return
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		f.Close()
		return
	}
	f.Close()
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), wantHash) {
		log.Printf("Update verify fail ho gaya, install nahi kiya.")
		os.Remove(setupPath)
		return
	}
	log.Printf("Update verify ho gaya. Naya version install ho raha hai...")
	if err := exec.Command(setupPath, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART").Start(); err != nil {
		log.Printf("Update install start nahi ho paya: %v", err)
		return
	}
	os.Exit(0)
}

func main() {
	loadConfig()
	setupLogging()
	fmt.Println("==============================================")
	fmt.Println(" Telegram Safe Control")
	fmt.Println(" Sirf ye exe run karna hai. Window band = PC disconnect.")
	fmt.Println(" Telegram par /pcs, /status, /ping, /help, /nick aur /revoke chalenge.")
	fmt.Println(" Logs: is window me aur control.log me.")
	fmt.Println("==============================================")
	fmt.Println(" Version:", appVersion)

	go func() {
		for {
			checkUpdate()
			time.Sleep(6 * time.Hour)
		}
	}()

	backoff := 2 * time.Second
	for {
		start := time.Now()
		err := connectOnce()
		if time.Since(start) > 30*time.Second {
			backoff = 2 * time.Second
		}
		log.Printf("Relay connection band: %v. %s me dobara try kar raha hu...", err, backoff)
		time.Sleep(backoff)
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}
