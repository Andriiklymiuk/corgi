package watch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"andriiklymiuk/corgi/utils/agent/sendgate"
)

const (
	teamsLoginURL = "https://login.microsoftonline.com"
	teamsGraphURL = "https://graph.microsoft.com/v1.0"
	teamsPages    = 4

	TeamsScopeSend = "https://graph.microsoft.com/ChannelMessage.Send"
	TeamsScopeRead = "https://graph.microsoft.com/ChannelMessage.Read.All"
)

var ErrNoTeamsToken = errors.New("no Teams sign-in: corgi agent watch auth teams --client <application id> --tenant <tenant id>")

type TeamsChannel struct {
	Team    string
	Channel string
	Tenant  string
}

type TeamsMessage struct {
	Team    string
	Channel string
	ID      string
}

func teamsLink(link, kind string) (*url.URL, []string, bool) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || (u.Host != "teams.microsoft.com" && u.Host != "teams.cloud.microsoft") {
		return nil, nil, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 3 || parts[0] != "l" || parts[1] != kind || u.Query().Get("groupId") == "" {
		return nil, nil, false
	}
	return u, parts[2:], true
}

func ParseTeamsChannel(link string) (TeamsChannel, bool) {
	u, rest, ok := teamsLink(link, "channel")
	if !ok {
		return TeamsChannel{}, false
	}
	return TeamsChannel{Team: u.Query().Get("groupId"), Channel: rest[0], Tenant: u.Query().Get("tenantId")}, true
}

func ParseTeamsMessage(link string) (TeamsMessage, bool) {
	u, rest, ok := teamsLink(link, "message")
	if !ok || len(rest) < 2 {
		return TeamsMessage{}, false
	}
	id := rest[1]
	if parent := u.Query().Get("parentMessageId"); parent != "" {
		id = parent
	}
	return TeamsMessage{Team: u.Query().Get("groupId"), Channel: rest[0], ID: id}, true
}

func (m TeamsMessage) Link() string {
	return "https://teams.microsoft.com/l/message/" + url.PathEscape(m.Channel) + "/" + m.ID + "?groupId=" + url.QueryEscape(m.Team)
}

var teamsEmoji = map[string]string{
	"white_check_mark": "✅",
	"eyes":             "👀",
	"speech_balloon":   "💬",
}

func teamsReaction(emoji string) (string, error) {
	name := strings.Trim(strings.TrimSpace(emoji), ":")
	if mark, ok := teamsEmoji[name]; ok {
		return mark, nil
	}
	for _, r := range name {
		if r > 127 {
			return name, nil
		}
	}
	return "", fmt.Errorf("teams takes the emoji itself, or one of white_check_mark, eyes, speech_balloon: got %q", emoji)
}

func pullAddress(link string) string {
	link = strings.TrimSpace(link)
	for _, form := range []*regexp.Regexp{githubPull, gitlabMR} {
		if m := form.FindString(link); m != "" {
			return m
		}
	}
	return ""
}

func namesPull(text, link string) bool {
	link = pullAddress(link)
	if link == "" {
		return false
	}
	text = strings.ReplaceAll(text, `\/`, "/")
	for from := 0; ; {
		i := strings.Index(text[from:], link)
		if i < 0 {
			return false
		}
		end := from + i + len(link)
		if end == len(text) || text[end] < '0' || text[end] > '9' {
			return true
		}
		from = end
	}
}

type TeamsToken struct {
	Access  string
	Refresh string
}

type TeamsLogin struct {
	Tenant string
	Client string
	URL    string
	HTTP   *http.Client
}

func (l TeamsLogin) client() *http.Client {
	if l.HTTP != nil {
		return l.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (l TeamsLogin) endpoint(name string) string {
	base := teamsLoginURL
	if l.URL != "" {
		base = strings.TrimRight(l.URL, "/")
	}
	tenant := l.Tenant
	if tenant == "" {
		tenant = "organizations"
	}
	return base + "/" + url.PathEscape(tenant) + "/oauth2/v2.0/" + name
}

type teamsTokenReply struct {
	Access      string `json:"access_token"`
	Refresh     string `json:"refresh_token"`
	Error       string `json:"error"`
	Description string `json:"error_description"`
}

func (l TeamsLogin) form(ctx context.Context, name string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.endpoint(name), strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := l.client().Do(req)
	if err != nil {
		return fmt.Errorf("teams sign-in: %v", err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("teams sign-in: status %d", res.StatusCode)
	}
	return nil
}

type TeamsDeviceCode struct {
	Device   string `json:"device_code"`
	User     string `json:"user_code"`
	Verify   string `json:"verification_uri"`
	Expires  int    `json:"expires_in"`
	Interval int    `json:"interval"`
	Error    string `json:"error"`
	Detail   string `json:"error_description"`
}

func (l TeamsLogin) Start(ctx context.Context, scopes []string) (TeamsDeviceCode, error) {
	var code TeamsDeviceCode
	form := url.Values{"client_id": {l.Client}, "scope": {strings.Join(append(scopes, "offline_access"), " ")}}
	if err := l.form(ctx, "devicecode", form, &code); err != nil {
		return code, err
	}
	if code.Error != "" || code.Device == "" {
		return code, fmt.Errorf("teams sign-in refused: %s", firstLine(code.Error+" "+code.Detail))
	}
	return code, nil
}

func (l TeamsLogin) Wait(ctx context.Context, code TeamsDeviceCode, sleep func(time.Duration)) (TeamsToken, error) {
	wait := time.Duration(code.Interval) * time.Second
	if wait <= 0 {
		wait = 5 * time.Second
	}
	deadline := time.Now().Add(time.Duration(code.Expires) * time.Second)
	form := url.Values{"client_id": {l.Client}, "device_code": {code.Device}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}
	for {
		var reply teamsTokenReply
		if err := l.form(ctx, "token", form, &reply); err != nil {
			return TeamsToken{}, err
		}
		switch reply.Error {
		case "":
			if reply.Refresh == "" {
				return TeamsToken{}, errors.New("teams sign-in gave no refresh token: the application must allow public client flows")
			}
			return TeamsToken{Access: reply.Access, Refresh: reply.Refresh}, nil
		case "slow_down":
			wait += 5 * time.Second
		case "authorization_pending":
		default:
			return TeamsToken{}, fmt.Errorf("teams sign-in refused: %s", firstLine(reply.Error+" "+reply.Description))
		}
		if code.Expires > 0 && time.Now().After(deadline) {
			return TeamsToken{}, errors.New("teams sign-in: the code expired before it was entered")
		}
		sleep(wait)
	}
}

func (l TeamsLogin) Refresh(ctx context.Context, refresh string) (TeamsToken, error) {
	var reply teamsTokenReply
	form := url.Values{"client_id": {l.Client}, "refresh_token": {refresh}, "grant_type": {"refresh_token"}}
	if err := l.form(ctx, "token", form, &reply); err != nil {
		return TeamsToken{}, err
	}
	if reply.Error != "" || reply.Access == "" {
		return TeamsToken{}, fmt.Errorf("teams sign-in is no longer valid (%s): %w", firstLine(reply.Error+" "+reply.Description), ErrNoTeamsToken)
	}
	if reply.Refresh == "" {
		reply.Refresh = refresh
	}
	return TeamsToken{Access: reply.Access, Refresh: reply.Refresh}, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return s
}

type TeamsPoster struct {
	Token string
	URL   string
	HTTP  *http.Client
	Gate  *sendgate.Gate
}

func (p *TeamsPoster) base() string {
	if p.URL != "" {
		return strings.TrimRight(p.URL, "/")
	}
	return teamsGraphURL
}

func (p *TeamsPoster) do(ctx context.Context, method, target string, body, out any) error {
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := p.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("teams: %v", err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode >= 300 {
		var fail struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &fail)
		return fmt.Errorf("teams: status %d %s", res.StatusCode, firstLine(fail.Error.Code+" "+fail.Error.Message))
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (p *TeamsPoster) messages(ch TeamsChannel) string {
	return p.base() + "/teams/" + url.PathEscape(ch.Team) + "/channels/" + url.PathEscape(ch.Channel) + "/messages"
}

func (p *TeamsPoster) FindPost(ctx context.Context, ch TeamsChannel, pull string) (TeamsMessage, bool, error) {
	next := p.messages(ch) + "?$top=50"
	var found struct {
		id string
		at string
	}
	for page := 0; page < teamsPages && next != ""; page++ {
		var res struct {
			Value []struct {
				ID      string `json:"id"`
				Created string `json:"createdDateTime"`
				Body    struct {
					Content string `json:"content"`
				} `json:"body"`
				Attachments []struct {
					Content string `json:"content"`
				} `json:"attachments"`
			} `json:"value"`
			Next string `json:"@odata.nextLink"`
		}
		if err := p.do(ctx, http.MethodGet, next, nil, &res); err != nil {
			return TeamsMessage{}, false, err
		}
		for _, m := range res.Value {
			text := m.Body.Content
			for _, a := range m.Attachments {
				text += "\n" + a.Content
			}
			if namesPull(text, pull) && m.Created > found.at {
				found.id, found.at = m.ID, m.Created
			}
		}
		next = res.Next
		if !strings.HasPrefix(next, p.base()+"/") {
			next = ""
		}
	}
	return TeamsMessage{Team: ch.Team, Channel: ch.Channel, ID: found.id}, found.id != "", nil
}

func (p *TeamsPoster) React(ctx context.Context, msg TeamsMessage, emoji string) error {
	mark, err := teamsReaction(emoji)
	if err != nil {
		return err
	}
	gate := p.Gate
	if gate == nil {
		gate = processGate
	}
	if err := gate.Allow("teams", msg.Channel+"/"+msg.ID, "react:"+mark); err != nil {
		return err
	}
	target := p.messages(TeamsChannel{Team: msg.Team, Channel: msg.Channel}) + "/" + url.PathEscape(msg.ID) + "/setReaction"
	return p.do(ctx, http.MethodPost, target, map[string]string{"reactionType": mark}, nil)
}
