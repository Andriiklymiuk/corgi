package watch

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/sendgate"
)

const (
	teamsChannelLink = "https://teams.microsoft.com/l/channel/19%3Aabc%40thread.tacv2/Code%20Review?groupId=team-1&tenantId=tenant-1"
	teamsMessageLink = "https://teams.microsoft.com/l/message/19%3Aabc%40thread.tacv2/1726000400000?groupId=team-1&tenantId=tenant-1&createdTime=1726000400000&parentMessageId=1726000400000"
)

func TestParseTeamsLinks(t *testing.T) {
	ch, ok := ParseTeamsChannel(teamsChannelLink)
	if !ok || ch.Team != "team-1" || ch.Channel != "19:abc@thread.tacv2" || ch.Tenant != "tenant-1" {
		t.Fatalf("channel = %+v %v", ch, ok)
	}
	msg, ok := ParseTeamsMessage(teamsMessageLink)
	if !ok || msg.Team != "team-1" || msg.Channel != "19:abc@thread.tacv2" || msg.ID != "1726000400000" {
		t.Fatalf("message = %+v %v", msg, ok)
	}
	reply, _ := ParseTeamsMessage(strings.Replace(teamsMessageLink, "/1726000400000?", "/1726000999000?", 1))
	if reply.ID != "1726000400000" {
		t.Fatalf("a reply's link must name its post, got %s", reply.ID)
	}
	for _, bad := range []string{"", "https://acme.slack.com/archives/C0RE/p1726000400000100", teamsChannelLink, "https://teams.microsoft.com/l/message/19%3Aabc/1"} {
		if _, ok := ParseTeamsMessage(bad); ok {
			t.Fatalf("%q is no Teams message link", bad)
		}
	}
	if moved, ok := ParseTeamsMessage(strings.Replace(teamsMessageLink, "teams.microsoft.com", "teams.cloud.microsoft", 1)); !ok || moved != msg {
		t.Fatalf("the teams.cloud.microsoft form must read the same: %+v %v", moved, ok)
	}
	if _, ok := ParseTeamsMessage(strings.Replace(teamsMessageLink, "teams.microsoft.com", "evilteams.microsoft.com", 1)); ok {
		t.Fatal("another host is no Teams link")
	}
	if again, ok := ParseTeamsMessage(msg.Link()); !ok || again != msg {
		t.Fatalf("Link() does not read back: %s", msg.Link())
	}
}

func TestNamesPullStopsAtTheNumber(t *testing.T) {
	link := "https://gitlab.com/acme/api/-/merge_requests/22"
	cases := map[string]bool{
		`"value": "https://gitlab.com/acme/api/-/merge_requests/22"`:                  true,
		`https:\/\/gitlab.com\/acme\/api\/-\/merge_requests\/22`:                      true,
		`see https://gitlab.com/acme/api/-/merge_requests/22/diffs`:                   true,
		`"value": "https://gitlab.com/acme/api/-/merge_requests/221"`:                 false,
		`https://gitlab.com/acme/web/-/merge_requests/22`:                             false,
		`.../merge_requests/221 and https://gitlab.com/acme/api/-/merge_requests/22.`: true,
	}
	for text, want := range cases {
		if got := namesPull(text, link+"/diffs#note_1"); got != want {
			t.Errorf("namesPull(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestTeamsReaction(t *testing.T) {
	for in, want := range map[string]string{"white_check_mark": "✅", ":eyes:": "👀", "✅": "✅"} {
		if got, err := teamsReaction(in); err != nil || got != want {
			t.Errorf("teamsReaction(%q) = %q %v", in, got, err)
		}
	}
	if _, err := teamsReaction("party_parrot"); err == nil {
		t.Error("an unknown name must be refused, Teams would store it as text")
	}
}

func TestTeamsFindPostAndReact(t *testing.T) {
	var reacted []string
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("page") == "":
			card := `{"body":[{"value":"https://gitlab.com/acme/api/-/merge_requests/221"}]}`
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":           []map[string]any{{"id": "100", "createdDateTime": "2026-01-01T10:00:00Z", "attachments": []map[string]any{{"content": card}}}},
				"@odata.nextLink": "http://" + r.Host + r.URL.Path + "?page=2",
			})
		case r.Method == http.MethodGet && r.URL.Query().Get("page") == "2":
			card := `{"body":[{"value":"https://gitlab.com/acme/api/-/merge_requests/22"}]}`
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []map[string]any{
					{"id": "200", "createdDateTime": "2026-01-01T09:00:00Z", "attachments": []map[string]any{{"content": card}}},
					{"id": "300", "createdDateTime": "2026-01-02T09:00:00Z", "body": map[string]any{"content": "again https://gitlab.com/acme/api/-/merge_requests/22"}},
				},
				"@odata.nextLink": "https://elsewhere.example/steal",
			})
		default:
			body, _ := io.ReadAll(r.Body)
			reacted = append(reacted, r.URL.Path+" "+string(body))
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	p := &TeamsPoster{Token: "tok", URL: srv.URL, Gate: sendgate.InMemory()}
	ch, _ := ParseTeamsChannel(teamsChannelLink)
	ctx := context.Background()

	msg, found, err := p.FindPost(ctx, ch, "https://gitlab.com/acme/api/-/merge_requests/22")
	if err != nil || !found || msg.ID != "300" {
		t.Fatalf("FindPost = %+v %v %v, want the newest post naming !22", msg, found, err)
	}
	if _, found, _ := p.FindPost(ctx, ch, "https://gitlab.com/acme/api/-/merge_requests/9"); found {
		t.Fatal("no post names !9")
	}
	if err := p.React(ctx, msg, "white_check_mark"); err != nil {
		t.Fatal(err)
	}
	want := `/teams/team-1/channels/19:abc@thread.tacv2/messages/300/setReaction {"reactionType":"✅"}`
	if len(reacted) != 1 || reacted[0] != want {
		t.Fatalf("reacted = %q, want %q", reacted, want)
	}
	if auth != "Bearer tok" {
		t.Fatalf("Authorization = %q", auth)
	}
}

func TestTeamsGraphErrorIsNamed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":"Forbidden","message":"Missing scope ChannelMessage.Read.All"}}`))
	}))
	defer srv.Close()
	ch, _ := ParseTeamsChannel(teamsChannelLink)
	_, _, err := (&TeamsPoster{Token: "tok", URL: srv.URL}).FindPost(context.Background(), ch, "https://gitlab.com/acme/api/-/merge_requests/22")
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "ChannelMessage.Read.All") {
		t.Fatalf("err = %v", err)
	}
}

func TestTeamsDeviceCodeSignIn(t *testing.T) {
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch {
		case strings.HasSuffix(r.URL.Path, "/tenant-1/oauth2/v2.0/devicecode"):
			if r.Form.Get("client_id") != "app-1" || !strings.Contains(r.Form.Get("scope"), "offline_access") {
				t.Errorf("devicecode form = %v", r.Form)
			}
			_, _ = w.Write([]byte(`{"device_code":"dev","user_code":"ABCD","verification_uri":"https://microsoft.com/devicelogin","expires_in":900,"interval":1}`))
		case r.Form.Get("grant_type") == "refresh_token":
			if r.Form.Get("refresh_token") == "dead" {
				_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"expired\r\nTrace ID: x"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"access-2","refresh_token":"refresh-2"}`))
		default:
			if polls++; polls < 3 {
				_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"access-1","refresh_token":"refresh-1"}`))
		}
	}))
	defer srv.Close()

	login := TeamsLogin{Tenant: "tenant-1", Client: "app-1", URL: srv.URL}
	ctx := context.Background()
	code, err := login.Start(ctx, []string{TeamsScopeSend})
	if err != nil || code.User != "ABCD" {
		t.Fatalf("Start = %+v %v", code, err)
	}
	slept := 0
	token, err := login.Wait(ctx, code, func(time.Duration) { slept++ })
	if err != nil || token.Refresh != "refresh-1" || slept != 2 {
		t.Fatalf("Wait = %+v %v after %d sleeps", token, err, slept)
	}
	next, err := login.Refresh(ctx, token.Refresh)
	if err != nil || next.Access != "access-2" || next.Refresh != "refresh-2" {
		t.Fatalf("Refresh = %+v %v", next, err)
	}
	if _, err := login.Refresh(ctx, "dead"); err == nil || strings.Contains(err.Error(), "Trace ID") {
		t.Fatalf("a dead sign-in must say so in one line, got %v", err)
	}
}
