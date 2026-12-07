package httpd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/mobilebridge"
)

// pairingHost serves remote requests through a real LAN listener and local ones on the router.
type pairingHost struct {
	t        *testing.T
	bridge   *controllers.BridgeService
	lan      *LANManager
	router   chi.Router
	registry *mobilebridge.DeviceRegistry
	port     int
}

func newPairingHost(t *testing.T) *pairingHost {
	t.Helper()
	dir := t.TempDir()
	devices, err := mobilebridge.LoadAccessDevices(mobilebridge.AccessDevicesPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	registry, err := mobilebridge.LoadRegistry(mobilebridge.PushDevicesPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	codes := mobilebridge.NewPairingCodes(nil)
	bridge := &controllers.BridgeService{ConfigPath: mobilebridge.Path(dir), HostID: "h_test", Devices: devices, Codes: codes, PushDevices: registry}
	if err := mobilebridge.Save(bridge.ConfigPath, mobilebridge.State{Enabled: true, Password: "secret12", LoopbackOnly: true}); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	mountMobile(router, &controllers.MobileController{Bridge: bridge})
	mountMobileDevices(router, &controllers.MobileDevicesController{Registry: registry, Access: bridge})
	router.Route("/api/v1", func(r chi.Router) {
		(&controllers.PushController{Registry: registry, Devices: devices}).Register(r)
	})
	router.Get("/api/v1/sessions", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	lan := NewMobileLAN(router, bridge.HostID, 0, nil, nil)
	lan.UseDeviceCredentials(devices, codes)
	bridge.LAN = lan
	lan.SetPasswordHash(mobilebridge.HashPassword("secret12"))
	port, err := lan.StartLoopback(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lan.Stop(context.Background()) })
	return &pairingHost{t: t, bridge: bridge, lan: lan, router: router, registry: registry, port: port}
}

func (h *pairingHost) remote(method, path, bearer string, body any) (int, map[string]any) {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", h.port, path), reader)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	// A new connection per request, so a closed one is never reused.
	resp, err := (&http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var decoded map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return resp.StatusCode, decoded
}

func (h *pairingHost) local(method, path string, body any) (int, map[string]any) {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	h.router.ServeHTTP(rec, httptest.NewRequest(method, path, reader))
	var decoded map[string]any
	_ = json.NewDecoder(rec.Body).Decode(&decoded)
	return rec.Code, decoded
}

func (h *pairingHost) code() string {
	h.t.Helper()
	status, body := h.local(http.MethodPost, "/api/v1/mobile/pairing-code", nil)
	code, _ := body["code"].(string)
	if status != http.StatusOK || len(code) != 8 {
		h.t.Fatalf("pairing code: status=%d body=%v", status, body)
	}
	return code
}

func (h *pairingHost) pair(bearer, name string) (string, string) {
	h.t.Helper()
	status, body := h.remote(http.MethodPost, devicePairPath, bearer, map[string]string{"name": name, "platform": "ios"})
	id, _ := body["deviceId"].(string)
	token, _ := body["token"].(string)
	if status != http.StatusOK || id == "" || !strings.HasPrefix(token, mobilebridge.DeviceTokenPrefix) || body["hostId"] != "h_test" {
		h.t.Fatalf("pair with %q: status=%d body=%v", name, status, body)
	}
	return id, token
}

func (h *pairingHost) sessions(bearer string) int {
	h.t.Helper()
	status, _ := h.remote(http.MethodGet, "/api/v1/sessions", bearer, nil)
	return status
}

func (h *pairingHost) rows() []map[string]any {
	h.t.Helper()
	status, body := h.local(http.MethodGet, "/api/v1/mobile/devices", nil)
	if status != http.StatusOK {
		h.t.Fatalf("list devices: status=%d body=%v", status, body)
	}
	var rows []map[string]any
	for _, row := range body["devices"].([]any) {
		rows = append(rows, row.(map[string]any))
	}
	return rows
}

func TestPairingCodePairsOneDevice(t *testing.T) {
	h := newPairingHost(t)
	code := h.code()
	if got := h.sessions(code); got != http.StatusUnauthorized {
		t.Fatalf("pairing code on another route: %d", got)
	}
	_, token := h.pair(code, "Phone")
	if got := h.sessions(token); got != http.StatusOK {
		t.Fatalf("device token: %d", got)
	}
	// The answer says which credential paired, so a device knows a code is spent.
	for bearer, want := range map[string]string{h.code(): "pairing-code", "secret12": "password"} {
		if _, body := h.remote(http.MethodPost, devicePairPath, bearer, nil); body["credential"] != want {
			t.Fatalf("credential = %v, want %s", body["credential"], want)
		}
	}
	if status, body := h.remote(http.MethodPost, devicePairPath, code, nil); status != http.StatusUnauthorized {
		t.Fatalf("a pairing code worked twice: status=%d body=%v", status, body)
	}
	// Without the remote listener's check there is no credential to pair with.
	if status, _ := h.local(http.MethodPost, devicePairPath, nil); status != http.StatusForbidden {
		t.Fatalf("pairing on the loopback listener: %d", status)
	}
	// The loopback-only routes are not served to a paired device.
	for _, path := range []string{"/api/v1/mobile/pairing-code", "/api/v1/mobile/require-device-credentials", "/api/v1/mobile/devices"} {
		if status, _ := h.remote(http.MethodPost, path, token, nil); status != http.StatusNotFound {
			t.Fatalf("%s reachable by a paired device: %d", path, status)
		}
	}
}

func TestOnlyACodeOrThePasswordPairs(t *testing.T) {
	h := newPairingHost(t)
	_, token := h.pair("secret12", "Laptop")
	if status, _ := h.remote(http.MethodPost, devicePairPath, token, nil); status != http.StatusForbidden {
		t.Fatalf("a device token paired another device: %d", status)
	}
	// A device token is enough to link the host into an account.
	status, issued := h.remote(http.MethodPost, "/api/v1/remote-host/account-token", token, nil)
	account, _ := issued["token"].(string)
	if status != http.StatusOK || len(account) != 64 {
		t.Fatalf("account token for a device: status=%d body=%v", status, issued)
	}
	if got := h.sessions(account); got != http.StatusOK {
		t.Fatalf("account token: %d", got)
	}
	if status, _ := h.remote(http.MethodPost, devicePairPath, account, nil); status != http.StatusForbidden {
		t.Fatalf("the account token paired a device: %d", status)
	}
	for _, wrong := range []string{"", "wrongcod", mobilebridge.DeviceTokenPrefix + strings.Repeat("0", 64)} {
		if status, _ := h.remote(http.MethodPost, devicePairPath, wrong, nil); status != http.StatusUnauthorized {
			t.Fatalf("pairing with %q: %d", wrong, status)
		}
	}
}

func TestRequireDeviceCredentialsRefusesThePassword(t *testing.T) {
	h := newPairingHost(t)
	_, token := h.pair(h.code(), "Phone")
	_, issued := h.remote(http.MethodPost, "/api/v1/remote-host/account-token", "secret12", nil)
	account, _ := issued["token"].(string)

	status, body := h.local(http.MethodPost, "/api/v1/mobile/require-device-credentials", map[string]bool{"enabled": true})
	if status != http.StatusOK || body["requireDeviceCredentials"] != true {
		t.Fatalf("turn on: status=%d body=%v", status, body)
	}
	// More attempts than the lockout allows: the device is never locked out.
	for range 7 {
		status, body := h.remote(http.MethodGet, "/api/v1/sessions", "secret12", nil)
		if status != http.StatusUnauthorized || body["code"] != "DEVICE_CREDENTIAL_REQUIRED" {
			t.Fatalf("password after the switch: status=%d body=%v", status, body)
		}
	}
	if status, _ := h.remote(http.MethodPost, devicePairPath, "secret12", nil); status != http.StatusUnauthorized {
		t.Fatalf("the password still pairs: %d", status)
	}
	if h.sessions(token) != http.StatusOK || h.sessions(account) != http.StatusOK {
		t.Fatal("a device token or the account token stopped working")
	}
	h.pair(h.code(), "Tablet")

	// The setting survives a daemon restart.
	state, err := mobilebridge.Load(h.bridge.ConfigPath)
	if err != nil || !state.RequireDeviceCredentials {
		t.Fatalf("saved state: %+v %v", state, err)
	}
	restarted := NewMobileLAN(h.router, "h_test", 0, nil, nil)
	if err := (&controllers.BridgeService{LAN: restarted}).RestoreOnBoot(mobilebridge.State{Enabled: true, Password: "secret12", LoopbackOnly: true, RequireDeviceCredentials: true}); err != nil {
		t.Fatal(err)
	}
	defer restarted.Stop(context.Background())
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/v1/sessions", restarted.BoundPort()), nil)
	req.Header.Set("Authorization", "Bearer secret12")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("password after a restart: %d", resp.StatusCode)
	}

	if status, body := h.local(http.MethodPost, "/api/v1/mobile/require-device-credentials", map[string]bool{"enabled": false}); status != http.StatusOK || body["requireDeviceCredentials"] != false {
		t.Fatalf("turn off: status=%d body=%v", status, body)
	}
	if got := h.sessions("secret12"); got != http.StatusOK {
		t.Fatalf("password after turning the switch off: %d", got)
	}
}

// openConnection returns a connection authenticated with bearer and kept open.
func (h *pairingHost) openConnection(bearer string) net.Conn {
	h.t.Helper()
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", h.port))
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = conn.Close() })
	_, _ = fmt.Fprintf(conn, "GET /api/v1/sessions HTTP/1.1\r\nHost: host\r\nAuthorization: Bearer %s\r\n\r\n", bearer)
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		h.t.Fatalf("open connection: %v %v", resp, err)
	}
	resp.Body.Close()
	return conn
}

func closedByHost(conn net.Conn) bool {
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	_, err := conn.Read(make([]byte, 1))
	return errors.Is(err, io.EOF)
}

func TestRemovingADeviceRevokesItAlone(t *testing.T) {
	h := newPairingHost(t)
	phoneID, phone := h.pair(h.code(), "Phone")
	laptopID, laptop := h.pair(h.code(), "Laptop")
	push := func(bearer, installID string) {
		status, body := h.remote(http.MethodPost, "/api/v1/push/devices", bearer, map[string]string{"installId": installID, "token": "ExponentPushToken[" + installID + "]", "platform": "ios", "deviceName": installID})
		if status != http.StatusOK {
			t.Fatalf("register %s: status=%d body=%v", installID, status, body)
		}
	}
	push(phone, "install-phone")
	push("secret12", "install-old")
	_, issued := h.remote(http.MethodPost, "/api/v1/remote-host/account-token", laptop, nil)
	account, _ := issued["token"].(string)

	rows := map[string]map[string]any{}
	for _, row := range h.rows() {
		rows[row["id"].(string)] = row
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %v", rows)
	}
	if row := rows[phoneID]; row["kind"] != "device" || row["installId"] != "install-phone" || row["notificationsEnabled"] != true || row["deviceName"] != "Phone" {
		t.Fatalf("phone row = %v", row)
	}
	if row := rows[laptopID]; row["kind"] != "device" || row["installId"] != "" || row["notificationsEnabled"] != false {
		t.Fatalf("laptop row = %v", row)
	}
	if row := rows["install-old"]; row["kind"] != "password" {
		t.Fatalf("password phone row = %v", row)
	}
	if row := rows[controllers.AccountDevicesID]; row["kind"] != "account" {
		t.Fatalf("account row = %v", row)
	}

	phoneConn, laptopConn := h.openConnection(phone), h.openConnection(laptop)
	if status, _ := h.local(http.MethodDelete, "/api/v1/mobile/devices/"+phoneID, nil); status != http.StatusNoContent {
		t.Fatalf("remove phone: %d", status)
	}
	// More attempts than the lockout allows: a removed device is never locked out.
	for range 7 {
		if status, body := h.remote(http.MethodGet, "/api/v1/sessions", phone, nil); status != http.StatusUnauthorized || body["code"] != "DEVICE_REVOKED" {
			t.Fatalf("a removed device: status=%d body=%v", status, body)
		}
	}
	if !closedByHost(phoneConn) {
		t.Fatal("the removed device's connection stayed open")
	}
	if closedByHost(laptopConn) {
		t.Fatal("removing one device closed another's connection")
	}
	if h.sessions(laptop) != http.StatusOK || h.sessions("secret12") != http.StatusOK || h.sessions(account) != http.StatusOK {
		t.Fatal("removing one device cut off another credential")
	}
	for _, device := range h.registry.List() {
		if device.InstallID == "install-phone" {
			t.Fatal("the removed device still has a push registration")
		}
	}

	// The account row revokes the shared account token and nothing else.
	if status, _ := h.local(http.MethodDelete, "/api/v1/mobile/devices/"+controllers.AccountDevicesID, nil); status != http.StatusNoContent {
		t.Fatalf("remove account row: %d", status)
	}
	if got := h.sessions(account); got != http.StatusUnauthorized {
		t.Fatalf("the account token after its row was removed: %d", got)
	}
	if h.sessions(laptop) != http.StatusOK {
		t.Fatal("unlinking the account cut off a device")
	}
	// A phone on the pairing password only loses its notifications.
	if status, _ := h.local(http.MethodDelete, "/api/v1/mobile/devices/install-old", nil); status != http.StatusNoContent {
		t.Fatalf("remove password phone: %d", status)
	}
	if got := len(h.rows()); got != 1 {
		t.Fatalf("rows left = %d, want the laptop only", got)
	}
}

func TestAPhoneThatForgetsTheHostLosesItsToken(t *testing.T) {
	h := newPairingHost(t)
	_, phone := h.pair(h.code(), "Phone")
	if status, _ := h.remote(http.MethodPost, "/api/v1/push/devices", phone, map[string]string{"installId": "install-phone"}); status != http.StatusOK {
		t.Fatalf("register: %d", status)
	}
	if status, _ := h.remote(http.MethodDelete, "/api/v1/push/pairings/install-phone", phone, nil); status != http.StatusNoContent {
		t.Fatalf("unpair: %d", status)
	}
	if got := h.sessions(phone); got != http.StatusUnauthorized {
		t.Fatalf("token after the phone forgot the host: %d", got)
	}
	if got := len(h.rows()); got != 0 {
		t.Fatalf("rows left = %d", got)
	}
}

func TestRegenerateRevokesEveryDevice(t *testing.T) {
	h := newPairingHost(t)
	_, phone := h.pair(h.code(), "Phone")
	_, issued := h.remote(http.MethodPost, "/api/v1/remote-host/account-token", phone, nil)
	account, _ := issued["token"].(string)
	unused := h.code()
	for installID, bearer := range map[string]string{"install-phone": phone, "install-old": "secret12"} {
		if status, _ := h.remote(http.MethodPost, "/api/v1/push/devices", bearer, map[string]string{"installId": installID}); status != http.StatusOK {
			t.Fatalf("register %s: %d", installID, status)
		}
	}
	// Both phones and the account.
	if got := len(h.rows()); got != 3 {
		t.Fatalf("rows before regenerate = %d", got)
	}
	phoneConn := h.openConnection(phone)

	status, body := h.local(http.MethodPost, "/api/v1/mobile/regenerate", nil)
	password, _ := body["password"].(string)
	if status != http.StatusOK || password == "" || password == "secret12" {
		t.Fatalf("regenerate: status=%d body=%v", status, body)
	}
	if !closedByHost(phoneConn) {
		t.Fatal("the device's connection stayed open after regenerate")
	}
	for name, credential := range map[string]string{"device token": phone, "account token": account, "old password": "secret12"} {
		if got := h.sessions(credential); got != http.StatusUnauthorized {
			t.Fatalf("%s after regenerate: %d", name, got)
		}
	}
	if status, _ := h.remote(http.MethodPost, devicePairPath, unused, nil); status != http.StatusUnauthorized {
		t.Fatalf("an unused pairing code survived regenerate: %d", status)
	}
	if got := len(h.rows()); got != 0 {
		t.Fatalf("rows left = %d", got)
	}
	h.pair(password, "Phone")
	h.pair(h.code(), "Laptop")
}

func TestAFailedRegenerateKeepsEveryDevice(t *testing.T) {
	h := newPairingHost(t)
	_, phone := h.pair(h.code(), "Phone")
	// The listener is bound to loopback, so starting it for the LAN fails.
	if err := mobilebridge.Save(h.bridge.ConfigPath, mobilebridge.State{Enabled: true, Password: "secret12"}); err != nil {
		t.Fatal(err)
	}
	if status, body := h.local(http.MethodPost, "/api/v1/mobile/regenerate", nil); status == http.StatusOK {
		t.Fatalf("regenerate succeeded: %v", body)
	}
	for name, credential := range map[string]string{"device token": phone, "password": "secret12"} {
		if got := h.sessions(credential); got != http.StatusOK {
			t.Fatalf("%s after a failed regenerate: %d", name, got)
		}
	}
}

// The LAN listener remains credentialed even when reached through a loopback
// proxy; the primary loopback router retains its existing local behavior.
func TestForkAgentAccountsRequireDeviceCredentials(t *testing.T) {
	h := newPairingHost(t)
	h.router.HandleFunc("/api/v1/agents/accounts", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h.router.HandleFunc("/api/v1/agents/accounts/*", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	id, token := h.pair(h.code(), "fork desktop")
	h.lan.SetAccountTokenHash(mobilebridge.HashPassword("account-secret"))
	// Includes upstream #8555's API-key routes, which carry a provider secret.
	for _, path := range []string{"/api/v1/agents/accounts", "/api/v1/agents/accounts/", "/api/v1/agents/accounts/login", "/api/v1/agents/accounts/sessions/ao-1", "/api/v1/agents/accounts/api-keys", "/api/v1/agents/accounts/acct-1/api-key"} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete} {
			for _, tc := range []struct {
				name, credential string
				want             int
			}{
				{"shared password", "secret12", http.StatusUnauthorized},
				{"paired device", token, http.StatusOK},
				{"account", "account-secret", http.StatusOK},
			} {
				if got, _ := h.remote(method, path, tc.credential, nil); got != tc.want {
					t.Fatalf("%s %s %s: got %d want %d", method, path, tc.name, got, tc.want)
				}
			}
			if got, _ := h.local(method, path, nil); got != http.StatusOK {
				t.Fatalf("loopback %s %s: %d", method, path, got)
			}
		}
	}
	if status, _ := h.local(http.MethodDelete, "/api/v1/mobile/devices/"+id, nil); status != http.StatusNoContent {
		t.Fatalf("revoke: %d", status)
	}
	if got, _ := h.remote(http.MethodGet, "/api/v1/agents/accounts", token, nil); got != http.StatusUnauthorized {
		t.Fatalf("revoked device: %d", got)
	}
	if got := h.sessions("secret12"); got != http.StatusOK {
		t.Fatalf("shared password on ordinary route: %d", got)
	}
}

// Usage carries account emails and limit history, so it follows the agent
// accounts rule: no shared password on the LAN listener, loopback unchanged.
func TestForkUsageRequiresDeviceCredentials(t *testing.T) {
	h := newPairingHost(t)
	h.router.HandleFunc("/api/v1/usage", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h.router.HandleFunc("/api/v1/usage/*", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h.router.HandleFunc("/api/v1/usagex", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	id, token := h.pair(h.code(), "fork desktop")
	h.lan.SetAccountTokenHash(mobilebridge.HashPassword("account-secret"))
	for _, path := range []string{"/api/v1/usage", "/api/v1/usage/limit-windows", "/api/v1/usage/limit-peaks", "/api/v1/usage/limit-history", "/api/v1/usage/report", "/api/v1/usage/sessions", "/api/v1/usage/prices"} {
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			for _, tc := range []struct {
				name, credential string
				want             int
			}{
				{"shared password", "secret12", http.StatusUnauthorized},
				{"paired device", token, http.StatusOK},
				{"account", "account-secret", http.StatusOK},
			} {
				got, body := h.remote(method, path, tc.credential, nil)
				if got != tc.want {
					t.Fatalf("%s %s %s: got %d want %d", method, path, tc.name, got, tc.want)
				}
				if tc.want == http.StatusUnauthorized && body["code"] != "DEVICE_CREDENTIAL_REQUIRED" {
					t.Fatalf("%s %s %s: code %v", method, path, tc.name, body["code"])
				}
			}
			if got, _ := h.local(method, path, nil); got != http.StatusOK {
				t.Fatalf("loopback %s %s: %d", method, path, got)
			}
		}
	}
	// Only the usage tree: a sibling path keeps the ordinary rule.
	if got, _ := h.remote(http.MethodGet, "/api/v1/usagex", "secret12", nil); got != http.StatusOK {
		t.Fatalf("sibling route with shared password: %d", got)
	}
	if status, _ := h.local(http.MethodDelete, "/api/v1/mobile/devices/"+id, nil); status != http.StatusNoContent {
		t.Fatalf("revoke: %d", status)
	}
	if got, body := h.remote(http.MethodGet, "/api/v1/usage/limit-windows", token, nil); got != http.StatusUnauthorized || body["code"] != "DEVICE_REVOKED" {
		t.Fatalf("revoked device: %d %v", got, body)
	}
}

// Fork (FORK.md): upstream #8789's loopback tunnel reaches every loopback
// service on the host, so the shared pairing password never opens it; a
// paired device or the account token does.
func TestForkLoopbackTunnelRequiresDeviceCredentials(t *testing.T) {
	h := newPairingHost(t)
	_, token := h.pair(h.code(), "fork desktop")
	h.lan.SetAccountTokenHash(mobilebridge.HashPassword("account-secret"))
	path := loopbackTunnelPath + "?port=9"
	got, body := h.remote(http.MethodGet, path, "secret12", nil)
	if got != http.StatusUnauthorized || body["code"] != "DEVICE_CREDENTIAL_REQUIRED" {
		t.Fatalf("shared password: got %d %v, want 401 DEVICE_CREDENTIAL_REQUIRED", got, body)
	}
	// Past auth, a request that is not a WebSocket upgrade is refused by the
	// tunnel itself, not by the credential rule.
	for name, credential := range map[string]string{"paired device": token, "account": "account-secret"} {
		if got, _ := h.remote(http.MethodGet, path, credential, nil); got != http.StatusBadRequest {
			t.Fatalf("%s: got %d, want the tunnel's 400", name, got)
		}
	}
	if !requiresDeviceCredential(loopbackTunnelPath) {
		t.Fatal("requiresDeviceCredential(loopbackTunnelPath) = false")
	}
}

// Fork (FORK.md, auth seam): upstream #9169 served POST /hooks/{hookKey} on
// the LAN listener without auth, so the hook key alone started an agent run.
// The fork needs a paired device or the account token there; loopback callers
// keep calling hooks without one.
func TestForkLANHooksRequireCredential(t *testing.T) {
	h := newPairingHost(t)
	var runs atomic.Int32
	h.router.Post("/hooks/{hookKey}", func(w http.ResponseWriter, _ *http.Request) {
		runs.Add(1)
		w.WriteHeader(http.StatusAccepted)
	})
	_, token := h.pair(h.code(), "fork desktop")
	h.lan.SetAccountTokenHash(mobilebridge.HashPassword("account-secret"))
	const hook = "/hooks/Abc_12-x"
	if got, _ := h.remote(http.MethodPost, hook, "", map[string]string{"x": "y"}); got != http.StatusUnauthorized || runs.Load() != 0 {
		t.Fatalf("no credential: got %d with %d runs, want 401 and none", got, runs.Load())
	}
	got, body := h.remote(http.MethodPost, hook, "secret12", map[string]string{"x": "y"})
	if got != http.StatusUnauthorized || body["code"] != "DEVICE_CREDENTIAL_REQUIRED" || runs.Load() != 0 {
		t.Fatalf("shared password: got %d %v with %d runs, want 401 DEVICE_CREDENTIAL_REQUIRED and none", got, body, runs.Load())
	}
	for name, credential := range map[string]string{"paired device": token, "account": "account-secret"} {
		before := runs.Load()
		if got, _ := h.remote(http.MethodPost, hook, credential, map[string]string{"x": "y"}); got != http.StatusAccepted || runs.Load() != before+1 {
			t.Fatalf("%s: got %d, want 202 and one run", name, got)
		}
	}
	before := runs.Load()
	if got, _ := h.local(http.MethodPost, hook, map[string]string{"x": "y"}); got != http.StatusAccepted || runs.Load() != before+1 {
		t.Fatalf("loopback hook without a credential: got %d, want 202 and one run", got)
	}
	for path, want := range map[string]bool{"/hooks/abc": true, "/hooks": true, "/hooksx/abc": false} {
		if requiresDeviceCredential(path) != want {
			t.Fatalf("requiresDeviceCredential(%q) != %v", path, want)
		}
	}
}

// Fork (FORK.md, auth seam): remote computer use (upstream #8810) drives this
// computer's screen and input. Upstream's controller already wants a paired
// device; the LAN listener refuses the shared password before it gets there.
func TestForkRemoteComputerUseRequiresDeviceCredential(t *testing.T) {
	h := newPairingHost(t)
	h.router.HandleFunc("/api/v1/remote-computer-use", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h.router.HandleFunc("/api/v1/remote-computer-use/*", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	_, token := h.pair(h.code(), "fork desktop")
	h.lan.SetAccountTokenHash(mobilebridge.HashPassword("account-secret"))
	for _, path := range []string{"/api/v1/remote-computer-use", "/api/v1/remote-computer-use/call", "/api/v1/remote-computer-use/status"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			got, body := h.remote(method, path, "secret12", nil)
			if got != http.StatusUnauthorized || body["code"] != "DEVICE_CREDENTIAL_REQUIRED" {
				t.Fatalf("%s %s shared password: got %d %v, want 401 DEVICE_CREDENTIAL_REQUIRED", method, path, got, body)
			}
			for name, credential := range map[string]string{"paired device": token, "account": "account-secret"} {
				if got, _ := h.remote(method, path, credential, nil); got != http.StatusOK {
					t.Fatalf("%s %s %s: got %d, want 200", method, path, name, got)
				}
			}
			if got, _ := h.local(method, path, nil); got != http.StatusOK {
				t.Fatalf("loopback %s %s: %d", method, path, got)
			}
		}
	}
}

func TestForkAgentAccountsOriginBoundary(t *testing.T) {
	h := newPairingHost(t)
	_, token := h.pair(h.code(), "fork phone")
	handler := authMiddleware(h.lan.state, newLockout(time.Now), newMobileConnectReporter(nil, time.Now))(
		rendererOriginMiddleware([]string{"app://renderer"})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })))
	for _, tc := range []struct {
		origin, credential string
		want               int
	}{
		{"http://localhost", token, http.StatusNoContent},
		{"app://renderer", token, http.StatusNoContent},
		{"http://localhost", "secret12", http.StatusUnauthorized},
		{"https://evil.example", token, http.StatusForbidden},
		{"http://ao-preview.hostile.localhost:5181", token, http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/accounts/login", nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Authorization", "Bearer "+tc.credential)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("origin %s: got %d want %d", tc.origin, rec.Code, tc.want)
		}
	}
}
