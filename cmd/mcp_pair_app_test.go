package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"andriiklymiuk/corgi/utils/agent/pairing"
)

func appPairing(t *testing.T) (*pairWindow, http.Handler, *[]string, string) {
	t.Helper()
	store := pairing.StorePath(t.TempDir())
	window := &pairWindow{}
	var opened []string
	prevOpen, prevAsked := openPairFileInApp, appThatAsked
	openPairFileInApp = func(path, _ string) error { opened = append(opened, path); return nil }
	appThatAsked = func(*http.Request) string { return "" }
	t.Cleanup(func() { openPairFileInApp, appThatAsked = prevOpen, prevAsked })
	return window, pairAppHandler(window, store), &opened, store
}

func askToPairApp(h http.Handler, change func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765"+pairAppPath, nil)
	r.RemoteAddr = "127.0.0.1:50000"
	if change != nil {
		change(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestTheAppOnThisMacIsPairedByAFileNotByTheAnswer(t *testing.T) {
	window, h, opened, store := appPairing(t)
	w := askToPairApp(h, nil)
	if w.Code != http.StatusOK || len(*opened) != 1 {
		t.Fatalf("%d %s, opened %v", w.Code, w.Body, *opened)
	}
	raw, err := os.ReadFile((*opened)[0])
	if err != nil {
		t.Fatal(err)
	}
	var file PairFile
	if err := json.Unmarshal(raw, &file); err != nil || file.Code == "" || file.LocalURL != "http://127.0.0.1:8765" {
		t.Fatalf("%v %s", err, raw)
	}
	if strings.Contains(w.Body.String(), file.Code) {
		t.Fatal("the answer must never carry the code")
	}
	if info, _ := os.Stat((*opened)[0]); info.Mode().Perm() != 0o600 {
		t.Fatalf("only its owner reads the file: %v", info.Mode())
	}
	session, role := window.get()
	resp, status, msg := pairDevice(store, session, role, pairRequest{Code: file.Code, Device: "Corgi Agents for Mac (x)"})
	if status != 0 || resp.Token == "" {
		t.Fatalf("the code in the file pairs: %d %s", status, msg)
	}
	if again := askToPairApp(h, nil); again.Code != http.StatusTooManyRequests {
		t.Fatalf("a second ask right away waits: %d", again.Code)
	}
}

func TestNobodyButThisMacMayAskForTheApp(t *testing.T) {
	for name, change := range map[string]func(*http.Request){
		"another machine": func(r *http.Request) { r.RemoteAddr = "192.168.1.9:50000" },
		"a tunnel":        func(r *http.Request) { r.Header.Set("X-Forwarded-For", "203.0.113.5") },
		"a public name":   func(r *http.Request) { r.Host = "corgi.example.dev" },
		"a rebound name":  func(r *http.Request) { r.Host = "evil.example:8765" },
		"a web page":      func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
	} {
		_, h, opened, _ := appPairing(t)
		if w := askToPairApp(h, change); w.Code != http.StatusForbidden || len(*opened) != 0 {
			t.Errorf("%s: %d, opened %v", name, w.Code, *opened)
		}
	}
}

func TestTheAppLeavesAnotherDevicesWindowAlone(t *testing.T) {
	window, h, opened, _ := appPairing(t)
	phone, code, _ := pairing.NewSession()
	window.set(phone, "")
	askToPairApp(h, nil)
	if got, _ := window.get(); got.Code() != code || !got.Open() {
		t.Fatal("the code a phone is typing still works")
	}
	window, h, opened, _ = appPairing(t)
	viewer, _, _ := pairing.NewSession()
	window.set(viewer, pairing.RoleViewer)
	if w := askToPairApp(h, nil); w.Code != http.StatusConflict || len(*opened) != 0 || !viewer.Open() {
		t.Fatalf("a viewer's window is not the app's: %d", w.Code)
	}
}

func TestMuteKinds(t *testing.T) {
	got, err := parseMuteKinds("requests, chat, pr.review")
	if err != nil || strings.Join(got, " ") != "review.requested chat.message pr.review" {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := parseMuteKinds("none"); err != nil || got != nil {
		t.Fatalf("none rings for everything: %v %v", got, err)
	}
	if _, err := parseMuteKinds("nonsense"); err == nil {
		t.Fatal("an unknown word is refused")
	}
}
