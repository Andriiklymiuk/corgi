package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"andriiklymiuk/corgi/utils"
	"andriiklymiuk/corgi/utils/agent/pairing"
)

const (
	pairAppPath     = "/pair/app"
	macStoreApp     = "com.andriiklymiuk.corgi"
	pairAppFileName = "this-mac.corgipair"
	pairAppEvery    = 5 * time.Second
)

var openPairFileInApp = func(path, app string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("the app is for macOS")
	}
	args := []string{"-b", macStoreApp, path}
	if app != "" {
		args = []string{"-a", app, path}
	}
	if out, err := exec.Command("open", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// A Mac can hold several copies of the app; only the one that asked is waiting.
var appThatAsked = func(r *http.Request) string {
	_, raw, _ := net.SplitHostPort(r.RemoteAddr)
	port, err := strconv.Atoi(raw)
	if err != nil || runtime.GOOS != "darwin" {
		return ""
	}
	for _, pid := range utils.ConnectedPIDs(port) {
		if pid == os.Getpid() {
			continue
		}
		out, err := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(pid)).Output()
		bundle, _, inApp := strings.Cut(strings.TrimSpace(string(out)), "/Contents/MacOS/")
		if err != nil || !inApp {
			continue
		}
		id, err := exec.Command("plutil", "-extract", "CFBundleIdentifier", "raw", filepath.Join(bundle, "Contents", "Info.plist")).Output()
		if err == nil && strings.TrimSpace(string(id)) == macStoreApp {
			return bundle
		}
	}
	return ""
}

// The answer never carries the code: it goes into a file opened in the app on this Mac.
func pairAppHandler(window *pairWindow, storePath string) http.Handler {
	var mu sync.Mutex
	var last time.Time
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(headerCacheControl, "no-store")
		w.Header().Set(headerContentType, mimeJSON)
		if r.Method != http.MethodPost {
			writePairError(w, http.StatusMethodNotAllowed, "POST to pair the app on this Mac")
			return
		}
		if !askedOnThisMachine(r) {
			writePairError(w, http.StatusForbidden, "only the app on this Mac can ask for this")
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if time.Since(last) < pairAppEvery {
			writePairError(w, http.StatusTooManyRequests, "asked a moment ago - try again in a few seconds")
			return
		}
		last = time.Now()
		session, err := window.forApp()
		if err != nil {
			writePairError(w, http.StatusConflict, err.Error())
			return
		}
		path, err := writeAppPairFile(filepath.Dir(storePath), "http://"+r.Host, session)
		if err == nil {
			err = openPairFileInApp(path, appThatAsked(r))
		}
		if err != nil {
			utils.Infof("pairing: could not open the app: %v\n", err)
			writePairError(w, http.StatusInternalServerError, "corgi could not open the app - run corgi agent pair --file and open the file it writes")
			return
		}
		time.AfterFunc(pairing.CodeTTL, func() { _ = os.Remove(path) })
		_ = json.NewEncoder(w).Encode(map[string]bool{"opened": true})
	})
}

// A tunnel, a web page and a rebound name all arrive over loopback too.
func askedOnThisMachine(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return fromThisMachine(r) && ip != nil && ip.IsLoopback() && r.Header.Get("Origin") == ""
}

func (p *pairWindow) forApp() (*pairing.Session, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.session.Open() {
		if p.role != "" {
			return nil, errors.New("a pairing window for another device is open - try again when it has paired")
		}
		return p.session, nil
	}
	session, _, err := pairing.NewSession()
	if err != nil {
		return nil, err
	}
	p.session, p.role = session, ""
	return session, nil
}

func writeAppPairFile(dir, base string, session *pairing.Session) (string, error) {
	host, _ := os.Hostname()
	path := filepath.Join(dir, pairAppFileName)
	data, err := json.MarshalIndent(PairFile{Corgi: APP_VERSION, Daemon: strings.TrimSuffix(host, ".local"), LocalURL: base, Code: session.Code(), Expires: session.ExpiresAt()}, "", "  ")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o600)
}
