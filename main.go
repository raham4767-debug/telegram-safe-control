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
	"crypto/rand"
	"crypto/sha256"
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
	"syscall"
	"time"
	"unsafe"

	"github.com/gorilla/websocket"
)

// Build time par GitHub Actions RELAY_URL variable se set hota hai.
var defaultRelayURL string

const appVersion = "2.0.1"

type Config struct {
	RelayURL string `json:"relay_url"`
	DeviceID string `json:"device_id"`
}

type wsMessage struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id,omitempty"`
	DeviceID  string `json:"device_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Version   string `json:"version,omitempty"`
	Text      string `json:"text,omitempty"`
}

var (
	cfg          Config
	configPath   string
	exeDir       string
	hostname     string
	user32       = syscall.NewLazyDLL("user32.dll")
	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	procMsgBox   = user32.NewProc("MessageBoxW")
	procTick64   = kernel32.NewProc("GetTickCount64")
	procMemStat  = kernel32.NewProc("GlobalMemoryStatusEx")
	procPower    = kernel32.NewProc("GetSystemPowerStatus")
	procConTitle = kernel32.NewProc("SetConsoleTitleW")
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
	configPath = filepath.Join(exeDir, "config.json")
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
	if cfg.DeviceID == "" {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			pauseAndExit("Device ID nahi ban payi.")
		}
		cfg.DeviceID = hex.EncodeToString(b[:])
	}
	if err := saveConfig(); err != nil {
		pauseAndExit("config.json save nahi ho paya: " + err.Error())
	}
	hostname, _ = os.Hostname()
	if hostname == "" {
		hostname = "PC"
	}
}

func setupLogging() {
	logPath := filepath.Join(exeDir, "control.log")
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
	battLine := "Battery: pata nahi (desktop ho sakta hai)"
	var ps systemPowerStatus
	if r, _, _ := procPower.Call(uintptr(unsafe.Pointer(&ps))); r != 0 && ps.BatteryLifePercent != 255 {
		ac := "battery par"
		if ps.ACLineStatus == 1 {
			ac = "charging/AC par"
		}
		battLine = fmt.Sprintf("Battery: %d%% (%s)", ps.BatteryLifePercent, ac)
	}
	return fmt.Sprintf("PC online hai.\nPC: %s\nVersion: %s\nTime: %s\nUptime: %s\n%s\n%s",
		hostname, appVersion, time.Now().Format("2006-01-02 15:04:05"), uptime.Round(time.Minute), memLine, battLine)
}

func connectOnce() error {
	header := http.Header{}
	header.Set("X-Device-ID", cfg.DeviceID)
	header.Set("X-Device-Name", hostname)
	conn, _, err := websocket.DefaultDialer.Dial(cfg.RelayURL, header)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.WriteJSON(wsMessage{Type: "register", DeviceID: cfg.DeviceID, Name: hostname, Version: appVersion}); err != nil {
		return err
	}
	log.Printf("Relay se connect ho gaya. PC name: %s", hostname)
	log.Printf("Telegram par bot ko /start bhejo, phir /status se status dekho.")
	for {
		var msg wsMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return err
		}
		switch msg.Type {
		case "status_request":
			log.Printf("Status request aayi")
			if err := conn.WriteJSON(wsMessage{Type: "status", RequestID: msg.RequestID, Text: statusText()}); err != nil {
				return err
			}
		case "ping":
			if err := conn.WriteJSON(wsMessage{Type: "pong", RequestID: msg.RequestID, Text: "Pong. " + hostname + " online hai."}); err != nil {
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
	fmt.Println(" Telegram par /status, /ping aur /help chalenge.")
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
