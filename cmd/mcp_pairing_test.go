package cmd

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/pairing"
	"andriiklymiuk/corgi/utils/tunnel"
)

func pairingFixture(t *testing.T) (*pairing.Session, string, string) {
	t.Helper()
	session, code, err := pairing.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	return session, code, pairing.StorePath(t.TempDir())
}

func postPair(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/pair", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPairEndpointIssuesADeviceToken(t *testing.T) {
	session, code, store := pairingFixture(t)
	h := pairingHandler(session, store)

	rec := postPair(t, h, `{"code":"`+code+`","device":"my-phone"}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var resp pairResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resp.Token, pairing.TokenPrefix) {
		t.Errorf("token = %q, want a device token", resp.Token)
	}
	if resp.Device != "my-phone" {
		t.Errorf("device = %q", resp.Device)
	}
}

func TestPairEndpointRefusesAReplayedCode(t *testing.T) {
	session, code, store := pairingFixture(t)
	h := pairingHandler(session, store)

	if rec := postPair(t, h, `{"code":"`+code+`","device":"first"}`); rec.Code != http.StatusOK {
		t.Fatalf("first pairing failed: %s", rec.Body)
	}

	rec := postPair(t, h, `{"code":"`+code+`","device":"attacker"}`)

	if rec.Code == http.StatusOK {
		t.Fatal("a used code must not pair a second device")
	}
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
}

func TestPairEndpointRefusesAWrongCode(t *testing.T) {
	session, _, store := pairingFixture(t)
	h := pairingHandler(session, store)

	rec := postPair(t, h, `{"code":"NOTTHECODE","device":"guesser"}`)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "token") {
		t.Error("a failed attempt must not return a token")
	}
}

func TestPairEndpointClosesAfterRepeatedGuesses(t *testing.T) {
	session, code, store := pairingFixture(t)
	h := pairingHandler(session, store)

	for range pairing.MaxAttempts {
		postPair(t, h, `{"code":"WRONGWRONG","device":"guesser"}`)
	}

	rec := postPair(t, h, `{"code":"`+code+`","device":"legitimate"}`)
	if rec.Code == http.StatusOK {
		t.Fatal("the window must stay closed after repeated wrong codes, even for the right one")
	}
}

func TestPairEndpointServesThePairPageOnGet(t *testing.T) {
	session, _, store := pairingFixture(t)
	h := pairingHandler(session, store)

	req := httptest.NewRequest(http.MethodGet, "/pair", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("content type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "device") || !strings.Contains(body, "location.hash") {
		t.Error("the pair page must ask for a device name and read the code from the URL fragment")
	}
	if strings.Contains(body, session.Code()) {
		t.Error("the pairing code must never be server-rendered into the page - it arrives only via the QR fragment")
	}
}

func TestPairEndpointGetWhenClosedSaysSoWithoutDetails(t *testing.T) {
	session, _, store := pairingFixture(t)
	session.Close()
	h := pairingHandler(session, store)

	req := httptest.NewRequest(http.MethodGet, "/pair", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("a browser on a closed link must get a page, not JSON: %q", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "/app") || !strings.Contains(body, "corgi_token") {
		t.Error("the closed page must route an already-paired browser to the launcher")
	}
	if strings.Contains(body, session.Code()) || strings.Contains(body, "expired") && strings.Contains(body, "used by") {
		t.Error("the closed page must not reveal the code or why the window closed")
	}
}

func TestPairEndpointRejectsOtherMethods(t *testing.T) {
	session, _, store := pairingFixture(t)
	h := pairingHandler(session, store)

	req := httptest.NewRequest(http.MethodPut, "/pair", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", rec.Code)
	}
}

func TestPairEndpointRejectsAHugeBody(t *testing.T) {
	session, _, store := pairingFixture(t)
	h := pairingHandler(session, store)

	rec := postPair(t, h, `{"code":"x","device":"`+strings.Repeat("A", maxPairBodyBytes*2)+`"}`)

	if rec.Code == http.StatusOK {
		t.Fatal("an oversized body must not be accepted")
	}
}

func TestPairEndpointRejectsMalformedJSON(t *testing.T) {
	session, _, store := pairingFixture(t)
	h := pairingHandler(session, store)

	rec := postPair(t, h, `{not json`)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestPairEndpointRefusedWhenTheWindowIsClosed(t *testing.T) {
	session, code, store := pairingFixture(t)
	session.Close()
	h := pairingHandler(session, store)

	rec := postPair(t, h, `{"code":"`+code+`","device":"late"}`)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
	if strings.Contains(strings.ToLower(rec.Body.String()), "expired") {
		t.Error("the closed-window response should not distinguish why")
	}
}

func pairedToken(t *testing.T, storeDir, device string) string {
	t.Helper()
	store := pairing.StorePath(storeDir)
	session, code, err := pairing.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	token, err := pairing.Pair(store, session, code, device)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestBearerAuthAcceptsAPairedDevice(t *testing.T) {
	dir := t.TempDir()
	token := pairedToken(t, dir, "phone")
	reached := false
	h := bearerAuth("server-token", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached = true
	}), pairing.StorePath(dir))

	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	h.ServeHTTP(httptest.NewRecorder(), req)

	if !reached {
		t.Error("a paired device's own token must be accepted, so a phone never holds the server token")
	}
}

func TestBearerAuthStillAcceptsTheServerToken(t *testing.T) {
	dir := t.TempDir()
	reached := false
	h := bearerAuth("server-token", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached = true
	}), pairing.StorePath(dir))

	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer server-token")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if !reached {
		t.Error("existing clients using the server token must keep working")
	}
}

func TestBearerAuthRejectsARevokedDevice(t *testing.T) {
	dir := t.TempDir()
	token := pairedToken(t, dir, "phone")
	path := pairing.StorePath(dir)

	store, err := pairing.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Revoke("phone")
	if err := pairing.Save(path, store); err != nil {
		t.Fatal(err)
	}

	reached := false
	h := bearerAuth("server-token", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached = true
	}), path)
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if reached {
		t.Fatal("a revoked device must lose access immediately - a lost phone is the whole reason revocation exists")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestBearerAuthRejectsUnknownTokens(t *testing.T) {
	dir := t.TempDir()
	pairedToken(t, dir, "phone")

	for _, header := range []string{
		"",
		"Bearer nonsense",
		"Bearer " + pairing.TokenPrefix + "made-up",
		"Basic abc",
	} {
		reached := false
		h := bearerAuth("server-token", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			reached = true
		}), pairing.StorePath(dir))
		req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		h.ServeHTTP(httptest.NewRecorder(), req)

		if reached {
			t.Errorf("header %q was accepted", header)
		}
	}
}

func TestBearerAuthUnchangedWhenNothingIsConfigured(t *testing.T) {
	reached := false
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })

	h := bearerAuth("", next, "")
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp", nil))

	if !reached {
		t.Error("no token and no device store should behave exactly as before")
	}
}

func TestDeviceStoreAloneStillGatesTheEndpoint(t *testing.T) {
	dir := t.TempDir()
	pairedToken(t, dir, "phone")

	reached := false
	h := bearerAuth("", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached = true
	}), pairing.StorePath(dir))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp", nil))

	if reached {
		t.Error("an unauthenticated request must not pass once a device store is in play")
	}
}

func TestDeviceStorePathIsUnderTheAgentDir(t *testing.T) {
	if got := pairing.StorePath("/data/agent"); got != filepath.Join("/data/agent", "devices.json") {
		t.Errorf("StorePath = %q", got)
	}
}

func TestPairRouteIsReachableWithoutAToken(t *testing.T) {
	session, code, store := pairingFixture(t)

	mux := http.NewServeMux()
	mux.Handle("/mcp", bearerAuth("server-token", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), store))
	mux.Handle("/pair", pairingHandler(session, store))

	req := httptest.NewRequest(http.MethodPost, "/pair", strings.NewReader(`{"code":"`+code+`","device":"phone"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("pairing without a token returned %d: %s", rec.Code, rec.Body)
	}
}

func TestMCPRouteStaysClosedWhilePairingIsOpen(t *testing.T) {
	session, _, store := pairingFixture(t)
	reached := false

	mux := http.NewServeMux()
	mux.Handle("/mcp", bearerAuth("server-token", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached = true
	}), store))
	mux.Handle("/pair", pairingHandler(session, store))

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", nil))

	if reached || rec.Code != http.StatusUnauthorized {
		t.Errorf("an open pairing window must not open the MCP endpoint: reached=%v status=%d", reached, rec.Code)
	}
}

func TestNoTokenAndNoPairedDevicesStaysOpen(t *testing.T) {
	dir := t.TempDir()
	if pairing.InspectStore(pairing.StorePath(dir)) != pairing.StoreEmpty {
		t.Fatal("fixture should have no paired devices")
	}

	reached := false
	h := bearerAuth("", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached = true
	}), "")
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp", nil))

	if !reached {
		t.Error("an endpoint the operator deliberately left open must stay open")
	}
}

func TestInspectStore(t *testing.T) {
	dir := t.TempDir()
	path := pairing.StorePath(dir)

	if got := pairing.InspectStore(path); got != pairing.StoreEmpty {
		t.Errorf("absent store = %v, want StoreEmpty", got)
	}
	pairedToken(t, dir, "phone")
	if got := pairing.InspectStore(path); got != pairing.StoreHasDevices {
		t.Errorf("paired store = %v, want StoreHasDevices", got)
	}
}

func TestInspectStoreDistinguishesUnreadable(t *testing.T) {
	dir := t.TempDir()
	pairedToken(t, dir, "phone")
	path := pairing.StorePath(dir)

	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := pairing.InspectStore(path); got != pairing.StoreUnreadable {
		t.Errorf("world-readable store = %v, want StoreUnreadable", got)
	}

	if err := os.WriteFile(path, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := pairing.InspectStore(path); got != pairing.StoreUnreadable {
		t.Errorf("corrupt store = %v, want StoreUnreadable", got)
	}
}

func TestProbeWaitsBeforeAskingDNS(t *testing.T) {
	origProbe := exposureProbe
	t.Cleanup(func() { exposureProbe = origProbe })

	var asked int
	exposureProbe = func(context.Context, string) tunnel.AccessResult {
		asked++
		return tunnel.AccessResult{Detail: "probe failed: dial tcp: lookup x: no such host"}
	}
	var waited []time.Duration
	sleep := func(context.Context, time.Duration) bool { return true }
	record := func(ctx context.Context, d time.Duration) bool {
		waited = append(waited, d)
		return sleep(ctx, d)
	}

	probeTunnelExposure(context.Background(), "https://x.trycloudflare.com/mcp", record)

	if len(waited) == 0 || waited[0] == 0 {
		t.Fatalf("the first probe must wait for DNS to propagate, waits=%v", waited)
	}
	if asked != len(probeDelays) {
		t.Errorf("an unresolved name must be retried: asked %d times, want %d", asked, len(probeDelays))
	}
	if mcpTunnelPrivate.Load() {
		t.Error("a failed probe must not mark the tunnel private")
	}
}

func TestProbeStopsOnceItGetsAnAnswer(t *testing.T) {
	origProbe := exposureProbe
	t.Cleanup(func() { exposureProbe = origProbe; mcpTunnelPrivate.Store(false) })

	var asked int
	exposureProbe = func(context.Context, string) tunnel.AccessResult {
		asked++
		return tunnel.AccessResult{Detail: "public endpoint"}
	}
	probeTunnelExposure(context.Background(), "https://x.trycloudflare.com/mcp",
		func(context.Context, time.Duration) bool { return true })
	if asked != 1 {
		t.Errorf("a real answer must end the retries, asked %d times", asked)
	}
}

func TestProbeGivesUpWhenTheServerStops(t *testing.T) {
	origProbe := exposureProbe
	t.Cleanup(func() { exposureProbe = origProbe })
	var asked int
	exposureProbe = func(context.Context, string) tunnel.AccessResult {
		asked++
		return tunnel.AccessResult{}
	}
	probeTunnelExposure(context.Background(), "https://x/mcp",
		func(context.Context, time.Duration) bool { return false })
	if asked != 0 {
		t.Errorf("a cancelled wait must not probe, asked %d times", asked)
	}
}

func TestWaitOrDoneRespectsCancellation(t *testing.T) {
	if !waitOrDone(context.Background(), time.Millisecond) {
		t.Error("a completed wait must report true")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if waitOrDone(ctx, time.Hour) {
		t.Error("a cancelled context must not wait out the delay")
	}
}

func TestBearerAuthRefusesAViewerDeviceOnMCP(t *testing.T) {
	session, code, store := pairingFixture(t)
	mux := http.NewServeMux()
	mux.Handle("/pair", pairingHandlerWithRole(session, store, pairing.RoleViewer))
	reached := false
	mux.Handle("/mcp", bearerAuth("server-token", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }), store))

	rec := postPair(t, mux, `{"code":"`+code+`","device":"teammate"}`)
	var paired struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &paired)

	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+paired.Token)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if reached || rec.Code != http.StatusUnauthorized {
		t.Fatalf("a viewer only reads the board; /mcp is every tool: reached=%v code=%d", reached, rec.Code)
	}
}

func TestBearerAuthRefusesAKeyedDeviceOnMCP(t *testing.T) {
	session, code, store := pairingFixture(t)
	phone, _ := ecdh.X25519().GenerateKey(rand.Reader)
	mux := http.NewServeMux()
	mux.Handle("/pair", pairingHandler(session, store))
	reached := false
	mux.Handle("/mcp", bearerAuth("server-token", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }), store))

	rec := postPair(t, mux, `{"code":"`+code+`","device":"phone","pubKey":"`+pairing.PublicKeyString(phone.PublicKey())+`"}`)
	var paired struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &paired)

	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+paired.Token)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if reached || rec.Code != http.StatusUnauthorized {
		t.Fatalf("a keyed device cannot seal the MCP stream, so its token alone must not open it: reached=%v code=%d", reached, rec.Code)
	}
}

func proofPairBody(t *testing.T, code string, phone *ecdh.PrivateKey, proofCode string) string {
	t.Helper()
	pub := pairing.PublicKeyString(phone.PublicKey())
	body, _ := json.Marshal(map[string]string{"device": "phone", "pubKey": pub, "proof": pairing.DeviceProof(proofCode, pub)})
	return string(body)
}

func TestPairByProofNeverSendsTheCodeOrAPlainToken(t *testing.T) {
	store := filepath.Join(t.TempDir(), "devices.json")
	session, code, err := pairing.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/pair", pairingHandler(session, store))
	phone, _ := ecdh.X25519().GenerateKey(rand.Reader)
	pub := pairing.PublicKeyString(phone.PublicKey())

	rec := postPair(t, mux, proofPairBody(t, code, phone, code))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get(pairProofHeader) != "2" {
		t.Fatal("the answer does not say this machine takes a proof")
	}
	var resp pairResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Token != "" || strings.Contains(rec.Body.String(), pairing.TokenPrefix) {
		t.Fatalf("the token travelled in the open: %s", rec.Body.String())
	}
	if resp.ServerProof != session.ServerProof(resp.ServerPubKey, pub) || resp.ServerProof == "" {
		t.Fatal("the machine did not prove it knows the code")
	}
	serverPub, err := pairing.ParsePublicKey(resp.ServerPubKey)
	if err != nil {
		t.Fatal(err)
	}
	key, err := pairing.SharedKeyOnDevice(phone, serverPub)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := pairing.Open(key, http.MethodPost, pairPath, []byte(resp.Sealed), time.Now())
	if err != nil {
		t.Fatalf("the phone could not open its token: %v", err)
	}
	var got struct{ Token string }
	_ = json.Unmarshal(plain, &got)
	devices, _ := pairing.Load(store)
	if _, ok := devices.AuthorizeDevice(got.Token); !ok {
		t.Fatalf("the sealed token %q is not a paired device", got.Token)
	}
}

func TestPairByProofRefusesAProofMadeForAnotherKey(t *testing.T) {
	store := filepath.Join(t.TempDir(), "devices.json")
	session, code, _ := pairing.NewSession()
	mux := http.NewServeMux()
	mux.Handle("/pair", pairingHandler(session, store))
	phone, _ := ecdh.X25519().GenerateKey(rand.Reader)
	thief, _ := ecdh.X25519().GenerateKey(rand.Reader)

	stolen := pairing.DeviceProof(code, pairing.PublicKeyString(phone.PublicKey()))
	body, _ := json.Marshal(map[string]string{"device": "phone", "pubKey": pairing.PublicKeyString(thief.PublicKey()), "proof": stolen})
	if rec := postPair(t, mux, string(body)); rec.Code != http.StatusForbidden {
		t.Fatalf("a proof moved to another key paired: %d %s", rec.Code, rec.Body.String())
	}
	if rec := postPair(t, mux, proofPairBody(t, code, phone, "WRONGWRONGWRONGWRONG")); rec.Code != http.StatusForbidden {
		t.Fatalf("a proof from a wrong code paired: %d", rec.Code)
	}
	body, _ = json.Marshal(map[string]string{"device": "phone", "proof": stolen})
	if rec := postPair(t, mux, string(body)); rec.Code != http.StatusForbidden {
		t.Fatalf("a proof with no key paired: %d", rec.Code)
	}
}

func TestPairByProofCountsGuesses(t *testing.T) {
	store := filepath.Join(t.TempDir(), "devices.json")
	session, code, _ := pairing.NewSession()
	mux := http.NewServeMux()
	mux.Handle("/pair", pairingHandler(session, store))
	phone, _ := ecdh.X25519().GenerateKey(rand.Reader)
	for i := 0; i < pairing.MaxAttempts; i++ {
		postPair(t, mux, proofPairBody(t, code, phone, "WRONGWRONGWRONGWRONG"))
	}
	if rec := postPair(t, mux, proofPairBody(t, code, phone, code)); rec.Code != http.StatusForbidden {
		t.Fatalf("the right proof paired after the guesses ran out: %d", rec.Code)
	}
}
