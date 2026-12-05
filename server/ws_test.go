package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func dialAuthed(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	idHash := sha256.Sum256(pub)
	deviceID := hex.EncodeToString(idHash[:])[:32]
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	reg := wsMessage{Type: "register", DeviceID: deviceID, Name: "TESTPC", PublicKey: base64.StdEncoding.EncodeToString(pub), Version: "test"}
	if err := conn.WriteJSON(reg); err != nil {
		t.Fatal(err)
	}
	var challenge wsMessage
	if err := conn.ReadJSON(&challenge); err != nil {
		t.Fatal(err)
	}
	nonce, err := base64.StdEncoding.DecodeString(challenge.Text)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, nonce)
	if err := conn.WriteJSON(wsMessage{Type: "auth", Text: base64.StdEncoding.EncodeToString(sig)}); err != nil {
		t.Fatal(err)
	}
	var ok wsMessage
	if err := conn.ReadJSON(&ok); err != nil {
		t.Fatal(err)
	}
	if ok.Type != "auth_ok" {
		t.Fatalf("auth_ok nahi mila: %s", ok.Type)
	}
	return conn
}

func expectClosed(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var msg wsMessage
	if err := conn.ReadJSON(&msg); err == nil {
		t.Fatalf("connection band hona chahiye tha, message mila: %+v", msg)
	}
}

func TestOversizedMessageRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(wsHandler))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn := dialAuthed(t, url)
	defer conn.Close()
	big := strings.Repeat("a", maxMessageSize+1024)
	if err := conn.WriteMessage(websocket.TextMessage, []byte(big)); err != nil {
		return
	}
	expectClosed(t, conn)
}

func TestInvalidJSONRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(wsHandler))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn := dialAuthed(t, url)
	defer conn.Close()
	if err := conn.WriteMessage(websocket.TextMessage, []byte("{invalid json")); err != nil {
		return
	}
	expectClosed(t, conn)
}

func TestValidRequestID(t *testing.T) {
	if !validRequestID("123456789-1") {
		t.Fatal("valid request id reject ho gaya")
	}
	for _, bad := range []string{"", "abc", "1-2-3", "-1", "1-", strings.Repeat("1", 40) + "-1"} {
		if validRequestID(bad) {
			t.Fatalf("invalid request id accept ho gaya: %q", bad)
		}
	}
}

func TestConnRateLimiter(t *testing.T) {
	l := &connRateLimiter{attempts: map[string][]time.Time{}}
	for i := 0; i < 10; i++ {
		if !l.allow("1.2.3.4") {
			t.Fatalf("attempt %d reject ho gaya", i+1)
		}
	}
	if l.allow("1.2.3.4") {
		t.Fatal("11th attempt accept ho gaya")
	}
}
