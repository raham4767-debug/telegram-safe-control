// Telegram Safe Control relay server.
//
// One Telegram bot serves many PCs: this relay holds the bot token
// (BOT_TOKEN environment variable on the server only, never in the exe),
// receives Telegram commands, and routes read-only status requests to
// PCs connected over WebSocket. PCs need no token, no chat ID and no
// pairing code: they just run the exe and connect.
//
// Commands (owner chat only; the first /start claims ownership unless
// OWNER_CHAT_ID is set in the environment):
//
//	/start, /help, /pcs, /status [pc-name], /ping
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type wsMessage struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id,omitempty"`
	DeviceID  string `json:"device_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Nickname  string `json:"nickname,omitempty"`
	Version   string `json:"version,omitempty"`
	Text      string `json:"text,omitempty"`
	Sig       string `json:"sig,omitempty"`
}

var deviceSecret string

func signMessage(m wsMessage) string {
	if deviceSecret == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(deviceSecret))
	mac.Write([]byte(m.Type + "|" + m.RequestID + "|" + m.Text))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyMessage(m wsMessage) bool {
	if deviceSecret == "" {
		return true
	}
	return hmac.Equal([]byte(signMessage(m)), []byte(m.Sig))
}

type pcConn struct {
	id       string
	name     string
	nickname string
	version  string
	conn     *websocket.Conn
	writeMu  sync.Mutex
}

type knownPC struct {
	id       string
	name     string
	nickname string
	version  string
	online   bool
	lastSeen time.Time
}

var (
	knownMu sync.Mutex
	known   = map[string]*knownPC{}
	istZone = func() *time.Location {
		if loc, err := time.LoadLocation("Asia/Kolkata"); err == nil {
			return loc
		}
		return time.FixedZone("IST", 5*3600+1800)
	}()
)

func (p *pcConn) displayName() string {
	if strings.TrimSpace(p.nickname) != "" {
		return p.nickname
	}
	return p.name
}

func markKnown(p *pcConn, online bool) {
	knownMu.Lock()
	defer knownMu.Unlock()
	k, ok := known[p.id]
	if !ok {
		k = &knownPC{id: p.id}
		known[p.id] = k
	}
	k.name = p.name
	k.nickname = p.nickname
	k.version = p.version
	k.online = online
	k.lastSeen = time.Now()
}

func offlinePCs() []*knownPC {
	knownMu.Lock()
	defer knownMu.Unlock()
	var out []*knownPC
	for _, k := range known {
		if !k.online {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].lastSeen.After(out[j].lastSeen) })
	return out
}

type releaseAsset struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Digest string `json:"digest"`
}

type releaseInfo struct {
	Tag    string
	Setup  releaseAsset
	HasSet bool
}

var (
	releaseMu     sync.Mutex
	releaseCached releaseInfo
	releaseAt     time.Time
)

// latestRelease GitHub se latest release ki jankari lata hai. Token
// sirf server par GITHUB_TOKEN env me rehta hai, exe me kabhi nahi.
func latestRelease() releaseInfo {
	releaseMu.Lock()
	defer releaseMu.Unlock()
	if time.Since(releaseAt) < 10*time.Minute && releaseCached.Tag != "" {
		return releaseCached
	}
	token := strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
	if token == "" {
		return releaseCached
	}
	req, err := http.NewRequest("GET", "https://api.github.com/repos/raham4767-debug/telegram-safe-control/releases/latest", nil)
	if err != nil {
		return releaseCached
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return releaseCached
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return releaseCached
	}
	var rel struct {
		TagName string         `json:"tag_name"`
		Assets  []releaseAsset `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return releaseCached
	}
	info := releaseInfo{Tag: strings.TrimPrefix(rel.TagName, "v")}
	for _, a := range rel.Assets {
		if a.Name == "TelegramSafeControl-Setup.exe" {
			info.Setup = a
			info.HasSet = true
		}
	}
	releaseCached = info
	releaseAt = time.Now()
	return info
}

func latestVersion() string {
	if info := latestRelease(); info.Tag != "" {
		return info.Tag
	}
	if v := strings.TrimSpace(os.Getenv("LATEST_VERSION")); v != "" {
		return v
	}
	return "2.0.0"
}

func (p *pcConn) send(msg wsMessage) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	return p.conn.WriteJSON(msg)
}

var (
	botToken   string
	ownerMu    sync.Mutex
	ownerChat  int64
	pcsMu      sync.Mutex
	pcs        = map[string]*pcConn{}
	pendingMu  sync.Mutex
	pending    = map[string]chan wsMessage{}
	reqCounter uint64
	httpClient = &http.Client{Timeout: 40 * time.Second}
	upgrader   = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
)

func shortID(id string) string {
	if len(id) > 6 {
		return id[:6]
	}
	return id
}

func getOwner() int64 {
	ownerMu.Lock()
	defer ownerMu.Unlock()
	return ownerChat
}

func setOwner(id int64) {
	ownerMu.Lock()
	ownerChat = id
	ownerMu.Unlock()
}

func notifyOwner(text string) {
	if owner := getOwner(); owner != 0 {
		sendMessage(owner, text)
	}
}

func listPCs() []*pcConn {
	pcsMu.Lock()
	defer pcsMu.Unlock()
	out := make([]*pcConn, 0, len(pcs))
	for _, p := range pcs {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func requestFromPC(p *pcConn, typ string) (string, error) {
	return requestFromPCText(p, typ, "")
}

func requestFromPCText(p *pcConn, typ, text string) (string, error) {
	n := atomic.AddUint64(&reqCounter, 1)
	reqID := fmt.Sprintf("%d-%d", time.Now().UnixNano(), n)
	ch := make(chan wsMessage, 1)
	pendingMu.Lock()
	pending[reqID] = ch
	pendingMu.Unlock()
	defer func() {
		pendingMu.Lock()
		delete(pending, reqID)
		pendingMu.Unlock()
	}()
	reqMsg := wsMessage{Type: typ, RequestID: reqID, Text: text}
	reqMsg.Sig = signMessage(reqMsg)
	if err := p.send(reqMsg); err != nil {
		return "", err
	}
	select {
	case resp := <-ch:
		return resp.Text, nil
	case <-time.After(6 * time.Second):
		return "", fmt.Errorf("timeout")
	}
}

func wsHandler(w http.ResponseWriter, r *http.Request) {
	if deviceSecret != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Device-Secret")), []byte(deviceSecret)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("ws upgrade failed: %v", err)
		return
	}
	conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var reg wsMessage
	if err := conn.ReadJSON(&reg); err != nil || reg.Type != "register" || reg.DeviceID == "" {
		log.Printf("ws register failed: %v", err)
		conn.Close()
		return
	}
	conn.SetReadDeadline(time.Time{})
	name := strings.TrimSpace(reg.Name)
	if name == "" {
		name = "PC"
	}
	pc := &pcConn{id: reg.DeviceID, name: name, nickname: strings.TrimSpace(reg.Nickname), version: strings.TrimSpace(reg.Version), conn: conn}
	pcsMu.Lock()
	if old, ok := pcs[pc.id]; ok {
		old.conn.Close()
	}
	pcs[pc.id] = pc
	pcsMu.Unlock()
	markKnown(pc, true)
	log.Printf("PC connected: %s (%s)", pc.name, shortID(pc.id))
	notifyOwner(fmt.Sprintf("PC connect ho gaya: %s (%s)\n/status bhej kar status dekho.", pc.displayName(), shortID(pc.id)))
	if pc.version != "" && pc.version != latestVersion() {
		notifyOwner(fmt.Sprintf("Update available hai: %s par version %s chal raha hai, naya version %s hai. App khud naya version download karke install kar lega, kuch karne ki zaroorat nahi hai.", pc.displayName(), pc.version, latestVersion()))
	}

	go func() {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
		}
	}()

	for {
		var msg wsMessage
		if err := conn.ReadJSON(&msg); err != nil {
			break
		}
		if !verifyMessage(msg) {
			continue
		}
		if msg.Type == "alert" && strings.TrimSpace(msg.Text) != "" {
			notifyOwner(msg.Text)
			continue
		}
		if msg.RequestID != "" {
			pendingMu.Lock()
			ch, ok := pending[msg.RequestID]
			pendingMu.Unlock()
			if ok {
				select {
				case ch <- msg:
				default:
				}
			}
		}
	}
	pcsMu.Lock()
	current := pcs[pc.id] == pc
	if current {
		delete(pcs, pc.id)
	}
	pcsMu.Unlock()
	if current {
		markKnown(pc, false)
	}
	conn.Close()
	log.Printf("PC disconnected: %s (%s)", pc.name, shortID(pc.id))
	notifyOwner(fmt.Sprintf("PC disconnect ho gaya: %s (%s)", pc.displayName(), shortID(pc.id)))
}

// --- Telegram ---

type tgResponse struct {
	OK          bool            `json:"ok"`
	Description string          `json:"description"`
	Result      json.RawMessage `json:"result"`
}

type tgChat struct {
	ID int64 `json:"id"`
}

type tgMessage struct {
	Chat tgChat `json:"chat"`
	Text string `json:"text"`
}

type tgUpdate struct {
	UpdateID int64      `json:"update_id"`
	Message  *tgMessage `json:"message"`
}

func apiCall(method string, form url.Values, out any) error {
	resp, err := httpClient.PostForm("https://api.telegram.org/bot"+botToken+"/"+method, form)
	if err != nil {
		return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), botToken, "***"))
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

func sendMessage(chatID int64, text string) {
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

func helpText() string {
	return "Telegram Safe Control commands:\n" +
		"/pcs - PC list (offline ka last seen bhi)\n" +
		"/status - sab PC ka status\n" +
		"/status <pc-name> - ek PC ka status\n" +
		"/nick <pc-name> <nickname> - PC ka nickname set karo\n" +
		"/ping - bot alive check\n" +
		"/help - ye list"
}

func pcsText() string {
	list := listPCs()
	offline := offlinePCs()
	if len(list) == 0 && len(offline) == 0 {
		return "Koi PC connected nahi hai. PC par exe chalao."
	}
	var b strings.Builder
	if len(list) > 0 {
		b.WriteString("Online PC:\n")
		for _, p := range list {
			v := p.version
			if v == "" {
				v = "pata nahi"
			}
			fmt.Fprintf(&b, "- %s (%s) version %s\n", p.displayName(), shortID(p.id), v)
		}
	}
	if len(offline) > 0 {
		b.WriteString("Offline PC:\n")
		for _, k := range offline {
			name := k.nickname
			if strings.TrimSpace(name) == "" {
				name = k.name
			}
			fmt.Fprintf(&b, "- %s (%s) last seen %s\n", name, shortID(k.id), k.lastSeen.In(istZone).Format("02 Jan 15:04"))
		}
	}
	return strings.TrimSpace(b.String())
}

func findPC(arg string) *pcConn {
	for _, p := range listPCs() {
		if strings.EqualFold(p.name, arg) || strings.EqualFold(p.nickname, arg) || strings.EqualFold(shortID(p.id), arg) ||
			strings.HasPrefix(strings.ToLower(p.name), strings.ToLower(arg)) || strings.HasPrefix(strings.ToLower(p.nickname), strings.ToLower(arg)) {
			return p
		}
	}
	return nil
}

func statusText(arg string) string {
	list := listPCs()
	if len(list) == 0 {
		return "Koi PC connected nahi hai. PC par exe chalao."
	}
	var targets []*pcConn
	if arg == "" {
		targets = list
	} else {
		if p := findPC(arg); p != nil {
			targets = append(targets, p)
		}
		if len(targets) == 0 {
			return "Ye PC nahi mila.\n\n" + pcsText()
		}
	}
	var b strings.Builder
	for _, p := range targets {
		fmt.Fprintf(&b, "— %s (%s)\n", p.displayName(), shortID(p.id))
		text, err := requestFromPC(p, "status_request")
		if err != nil {
			b.WriteString("Status nahi mila (PC busy ya disconnect ho gaya).\n\n")
		} else {
			b.WriteString(text + "\n\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func handleMessage(msg *tgMessage) {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return
	}
	fields := strings.Fields(text)
	cmd := strings.ToLower(fields[0])
	if i := strings.Index(cmd, "@"); i >= 0 {
		cmd = cmd[:i]
	}
	owner := getOwner()
	if owner == 0 {
		if cmd == "/start" {
			setOwner(msg.Chat.ID)
			log.Printf("Owner chat claim ho gayi: %d", msg.Chat.ID)
			sendMessage(msg.Chat.ID, "Connect ho gaya. Ye bot ab sirf tumhari chat obey karega.\n\n"+helpText()+"\n\n"+pcsText())
		}
		return
	}
	if msg.Chat.ID != owner {
		return
	}
	arg := ""
	if len(fields) > 1 {
		arg = strings.Join(fields[1:], " ")
	}
	switch cmd {
	case "/start", "/help":
		sendMessage(owner, helpText()+"\n\n"+pcsText())
	case "/pcs":
		sendMessage(owner, pcsText())
	case "/ping":
		sendMessage(owner, fmt.Sprintf("Pong. Relay chal raha hai. Connected PC: %d", len(listPCs())))
	case "/status":
		sendMessage(owner, statusText(arg))
	case "/nick":
		if len(fields) < 3 {
			sendMessage(owner, "Use: /nick <pc-name> <nickname>\n\n"+pcsText())
			return
		}
		p := findPC(fields[1])
		if p == nil {
			sendMessage(owner, "Ye PC nahi mila.\n\n"+pcsText())
			return
		}
		nick := strings.Join(fields[2:], " ")
		if _, err := requestFromPCText(p, "set_nickname", nick); err != nil {
			sendMessage(owner, "Nickname set nahi ho paya (PC busy ya disconnect ho gaya).")
			return
		}
		p.nickname = nick
		markKnown(p, true)
		sendMessage(owner, fmt.Sprintf("Nickname set ho gaya: %s (%s)", nick, p.name))
	default:
		sendMessage(owner, "Ye command available nahi hai.\n\n"+helpText())
	}
}

func telegramLoop() {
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

func main() {
	// Privacy: server koi log nahi likhta (PC naam/chat ID bhi nahi).
	log.SetOutput(io.Discard)
	deviceSecret = strings.TrimSpace(os.Getenv("DEVICE_SECRET"))
	botToken = strings.TrimSpace(os.Getenv("BOT_TOKEN"))
	if botToken == "" {
		log.Fatal("BOT_TOKEN environment variable set karo (server par, exe me nahi).")
	}
	if v := strings.TrimSpace(os.Getenv("OWNER_CHAT_ID")); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			setOwner(id)
		}
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/ws/device", wsHandler)
	mux.HandleFunc("/version", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, latestVersion())
	})
	mux.HandleFunc("/update/sha256", func(w http.ResponseWriter, r *http.Request) {
		info := latestRelease()
		if !info.HasSet || info.Setup.Digest == "" {
			http.Error(w, "update unavailable", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, strings.TrimPrefix(info.Setup.Digest, "sha256:"))
	})
	mux.HandleFunc("/update/setup.exe", func(w http.ResponseWriter, r *http.Request) {
		info := latestRelease()
		token := strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
		if !info.HasSet || token == "" {
			http.Error(w, "update unavailable", http.StatusServiceUnavailable)
			return
		}
		req, err := http.NewRequest("GET", info.Setup.URL, nil)
		if err != nil {
			http.Error(w, "update unavailable", http.StatusServiceUnavailable)
			return
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/octet-stream")
		client := &http.Client{Timeout: 120 * time.Second}
		resp, err := client.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				resp.Body.Close()
			}
			http.Error(w, "update unavailable", http.StatusServiceUnavailable)
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		io.Copy(w, resp.Body)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "ok")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "Telegram Safe Control relay chal raha hai.")
	})
	go telegramLoop()
	log.Printf("Relay listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}
