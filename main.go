//go:build windows

// Telegram Safe Control
//
// A visible, consent-based personal PC status helper for the owner's own
// Telegram chat. Safety boundaries are deliberate and fixed in code:
//   - The console window stays visible; closing it stops the bot.
//   - Only one authorized chat ID (set locally in config.json) is obeyed.
//   - Only three read-only commands exist: /status, /ping and /help.
//     There is no PC control action, no remote shell, no screenshot,
//     no keylogging, no file access, and no hidden mode.
//   - Every command is logged to the console and to control.log.
package main

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type Config struct {
	BotToken         string `json:"bot_token"`
	AuthorizedChatID int64  `json:"authorized_chat_id"`
}

type tgResponse struct {
	OK          bool            `json:"ok"`
	Description string          `json:"description"`
	Result      json.RawMessage `json:"result"`
}

type tgUser struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

type tgChat struct {
	ID int64 `json:"id"`
}

type tgMessage struct {
	MessageID int64  `json:"message_id"`
	From      tgUser `json:"from"`
	Chat      tgChat `json:"chat"`
	Text      string `json:"text"`
}

type tgUpdate struct {
	UpdateID int64      `json:"update_id"`
	Message  *tgMessage `json:"message"`
}

var (
	cfg             Config
	httpClient      = &http.Client{Timeout: 40 * time.Second}
	exeDir          string
	configPath      string
	pairingCode     string
	pairingAttempts int
	user32          = syscall.NewLazyDLL("user32.dll")
	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	procMsgBox      = user32.NewProc("MessageBoxW")
	procTick64      = kernel32.NewProc("GetTickCount64")
	procMemStat     = kernel32.NewProc("GlobalMemoryStatusEx")
	procPower       = kernel32.NewProc("GetSystemPowerStatus")
	procConTitle    = kernel32.NewProc("SetConsoleTitleW")
)

const (
	mbOK            = 0x00000000
	mbIconError     = 0x00000010
	mbTopMost       = 0x00040000
	mbSetForeground = 0x00010000
)

func sanitize(s string) string {
	if cfg.BotToken != "" {
		s = strings.ReplaceAll(s, cfg.BotToken, "***")
	}
	return s
}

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

func apiURL(method string) string {
	return "https://api.telegram.org/bot" + cfg.BotToken + "/" + method
}

func apiCall(method string, form url.Values, out any) error {
	resp, err := httpClient.PostForm(apiURL(method), form)
	if err != nil {
		return fmt.Errorf("%s", sanitize(err.Error()))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var tr tgResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return fmt.Errorf("bad Telegram response")
	}
	if !tr.OK {
		return fmt.Errorf("Telegram error: %s", tr.Description)
	}
	if out != nil {
		return json.Unmarshal(tr.Result, out)
	}
	return nil
}

func sendMessage(text string) {
	sendMessageTo(cfg.AuthorizedChatID, text)
}

func sendMessageTo(chatID int64, text string) {
	if len(text) > 3900 {
		text = text[:3900]
	}
	form := url.Values{}
	form.Set("chat_id", fmt.Sprintf("%d", chatID))
	form.Set("text", text)
	if err := apiCall("sendMessage", form, nil); err != nil {
		log.Printf("sendMessage failed: %v", err)
	}
}

func loadConfig() {
	exe, err := os.Executable()
	if err != nil {
		pauseAndExit("Exe path nahi mila.")
	}
	exeDir = filepath.Dir(exe)
	configPath = filepath.Join(exeDir, "config.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		pauseAndExit("config.json nahi mili.\n\nconfig.example.json ko copy karke config.json banao, phir usme apna BotFather token aur apni chat ID daalo. Token kisi ke saath share mat karo.")
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		pauseAndExit("config.json galat hai: " + err.Error())
	}
	if cfg.BotToken == "" || cfg.BotToken == "PASTE_BOTFATHER_TOKEN_HERE" {
		pauseAndExit("config.json me bot_token daalo (BotFather se milega).")
	}
	// authorized_chat_id 0 ho to pairing mode chalega: PC window me code
	// dikhega aur /pair <code> se chat ID apne aap save ho jayegi.
}

func generatePairingCode() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "000000"
	}
	n := binary.BigEndian.Uint32(b[:])
	return fmt.Sprintf("%06d", 100000+n%900000)
}

func saveConfig() error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath, append(data, '\n'), 0o600)
}

func handlePairing(msg *tgMessage, fields []string) {
	cmd := strings.ToLower(fields[0])
	if i := strings.Index(cmd, "@"); i >= 0 {
		cmd = cmd[:i]
	}
	if cmd != "/pair" {
		sendMessageTo(msg.Chat.ID, "Pehle pair karo. PC window me dikh raha code bhejo: /pair <code>")
		return
	}
	if len(fields) < 2 || fields[1] != pairingCode {
		pairingAttempts++
		log.Printf("Galat pairing attempt chat %d se (%d)", msg.Chat.ID, pairingAttempts)
		if pairingAttempts >= 5 {
			pairingCode = generatePairingCode()
			pairingAttempts = 0
			log.Printf("Bahut galat attempts. Naya pairing code: %s", pairingCode)
			fmt.Printf("\nNaya pairing code: %s\n", pairingCode)
		}
		sendMessageTo(msg.Chat.ID, "Pairing code galat hai. PC window wala code bhejo: /pair <code>")
		return
	}
	cfg.AuthorizedChatID = msg.Chat.ID
	if err := saveConfig(); err != nil {
		log.Printf("Pairing save failed: %v", err)
		sendMessageTo(msg.Chat.ID, "Pair save nahi ho paya. PC par config.json check karo.")
		cfg.AuthorizedChatID = 0
		return
	}
	log.Printf("Chat %d pair ho gayi", msg.Chat.ID)
	sendMessage("Pair ho gaya. Ab /help bhejo.")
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
	host, _ := os.Hostname()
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
	return fmt.Sprintf("PC online hai.\nPC: %s\nTime: %s\nUptime: %s\n%s\n%s",
		host, time.Now().Format("2006-01-02 15:04:05"), uptime.Round(time.Minute), memLine, battLine)
}

func helpText() string {
	return "Telegram Safe Control commands:\n" +
		"/status - PC online, RAM, battery\n" +
		"/ping - bot alive check\n" +
		"/help - ye list"
}

func handleMessage(msg *tgMessage) {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return
	}
	fields := strings.Fields(text)
	if cfg.AuthorizedChatID == 0 {
		handlePairing(msg, fields)
		return
	}
	if msg.Chat.ID != cfg.AuthorizedChatID {
		log.Printf("Unauthorized chat %d ka message ignore kiya", msg.Chat.ID)
		return
	}
	if !strings.HasPrefix(text, "/") {
		sendMessage("Command samajh nahi aaya. /help bhejo.")
		return
	}
	cmd := strings.ToLower(fields[0])
	if i := strings.Index(cmd, "@"); i >= 0 {
		cmd = cmd[:i]
	}
	log.Printf("Command mila: %s", cmd)

	switch cmd {
	case "/start", "/help":
		sendMessage(helpText())
	case "/ping":
		sendMessage("Pong. PC par bot window chal rahi hai. Time: " + time.Now().Format("15:04:05"))
	case "/status":
		sendMessage(statusText())
	default:
		sendMessage("Ye command available nahi hai.\n\n" + helpText())
	}
}

func main() {
	loadConfig()
	setupLogging()
	fmt.Println("==============================================")
	fmt.Println(" Telegram Safe Control")
	fmt.Println(" Ye window visible rahegi. Window band = bot band.")
	fmt.Println(" Sirf /status, /ping aur /help commands hain.")
	fmt.Println(" Pair hone ke baad sirf tumhari chat obey hogi.")
	fmt.Println(" Logs: is window me aur control.log me.")
	fmt.Println("==============================================")

	var me tgUser
	if err := apiCall("getMe", url.Values{}, &me); err != nil {
		pauseAndExit("Telegram bot se connect nahi ho paya. Token aur internet check karo.\n\n" + sanitize(err.Error()))
	}
	log.Printf("Bot connected: @%s", me.Username)
	if cfg.AuthorizedChatID == 0 {
		pairingCode = generatePairingCode()
		log.Printf("Pairing mode: Telegram par bot ko /pair %s bhejo", pairingCode)
		fmt.Printf("\nPairing code: %s\nTelegram par bot ko /pair %s bhejo\n\n", pairingCode, pairingCode)
	} else {
		log.Printf("Authorized chat ID set hai. Commands ke liye Telegram par /help bhejo.")
	}

	var offset int64
	for {
		form := url.Values{}
		form.Set("timeout", "25")
		form.Set("offset", fmt.Sprintf("%d", offset))
		form.Set("allowed_updates", `["message"]`)
		var updates []tgUpdate
		if err := apiCall("getUpdates", form, &updates); err != nil {
			log.Printf("getUpdates failed, retry in 3s: %v", err)
			time.Sleep(3 * time.Second)
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			if u.Message != nil {
				handleMessage(u.Message)
			}
		}
	}
}
