package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"andriiklymiuk/corgi/utils"
	"andriiklymiuk/corgi/utils/agent/sendgate"
	"andriiklymiuk/corgi/utils/agent/watch"
)

func teamsSignIn(ctx context.Context, login watch.TeamsLogin, sendOnly bool) (watch.TeamsToken, error) {
	if strings.TrimSpace(login.Client) == "" {
		return watch.TeamsToken{}, errors.New("teams: --client <application id> of the app registration to sign in as (public client flows on, delegated ChannelMessage.Send and ChannelMessage.Read.All)")
	}
	scopes := []string{watch.TeamsScopeSend}
	if !sendOnly {
		scopes = append(scopes, watch.TeamsScopeRead)
	}
	code, err := login.Start(ctx, scopes)
	if err != nil {
		return watch.TeamsToken{}, err
	}
	utils.Infof("open %s and enter the code %s\n", code.Verify, code.User)
	return login.Wait(ctx, code, time.Sleep)
}

func teamsReviewChannels(dir, workspace string) []string {
	specs, err := loadWatchSpecs(dir)
	if err != nil {
		return nil
	}
	for _, s := range specs {
		if s.Workspace == workspace {
			return s.TeamsReview
		}
	}
	return nil
}

func teamsPoster(ctx context.Context, dir, workspace string) (*watch.TeamsPoster, error) {
	own := watch.WorkspaceSecrets(dir, workspace)
	secrets := watch.LoadSecretsFor(dir, workspace)
	if strings.TrimSpace(secrets.TeamsRefresh) == "" {
		return nil, watch.ErrNoTeamsToken
	}
	token, err := watch.TeamsLogin{Tenant: secrets.TeamsTenant, Client: secrets.TeamsClient}.Refresh(ctx, secrets.TeamsRefresh)
	if err != nil {
		return nil, err
	}
	if token.Refresh != secrets.TeamsRefresh {
		if strings.TrimSpace(own.TeamsRefresh) != "" {
			own.TeamsRefresh = token.Refresh
			err = watch.SaveWorkspaceSecrets(dir, workspace, own)
		} else {
			machine := watch.MachineSecrets(dir)
			machine.TeamsRefresh = token.Refresh
			err = watch.SaveSecrets(dir, machine)
		}
		if err != nil {
			return nil, err
		}
	}
	return &watch.TeamsPoster{Token: token.Access, Gate: sendgate.For(dir)}, nil
}

type teamsFinder interface {
	FindPost(ctx context.Context, ch watch.TeamsChannel, pull string) (watch.TeamsMessage, bool, error)
}

func teamsReactTarget(ctx context.Context, key string, channels []string, finder func() (teamsFinder, error)) (watch.TeamsMessage, bool, error) {
	if msg, ok := watch.ParseTeamsMessage(key); ok {
		return msg, true, nil
	}
	ref := watch.PullRef(key)
	if ref == "" || len(channels) == 0 {
		return watch.TeamsMessage{}, false, nil
	}
	poster, err := finder()
	if err != nil {
		return watch.TeamsMessage{}, true, err
	}
	for _, link := range channels {
		ch, ok := watch.ParseTeamsChannel(link)
		if !ok {
			return watch.TeamsMessage{}, true, fmt.Errorf("teams reviewChannels wants the link of the channel (Copy link to channel in Teams), got %q", link)
		}
		msg, found, err := poster.FindPost(ctx, ch, key)
		if err != nil {
			return watch.TeamsMessage{}, true, fmt.Errorf("%w: pass the link of the message (Copy link in Teams) instead", err)
		}
		if found {
			return msg, true, nil
		}
	}
	return watch.TeamsMessage{}, true, fmt.Errorf("no review post names %s in the Teams review channel: pass the link of the message (Copy link in Teams) instead", ref)
}

func reactInTeams(dir string, req chatRequest, slackKnows reviewPostFinder) (bool, error) {
	key, emoji := strings.TrimSpace(req.Reply), strings.TrimSpace(req.React)
	if emoji == "" || strings.TrimSpace(req.Text) != "" || key == "" {
		return false, nil
	}
	if ref := watch.PullRef(key); ref != "" {
		if _, known := slackKnows(ref); known {
			return false, nil
		}
	}
	if _, isLink := watch.ParseTeamsMessage(key); strings.TrimSpace(req.As) == "bot" && (isLink || len(teamsReviewChannels(dir, req.Workspace)) > 0) {
		return true, errors.New("teams has no app voice: a reaction there is always yours, leave --as out")
	}
	ctx := context.Background()
	var poster *watch.TeamsPoster
	open := func() (teamsFinder, error) {
		var err error
		poster, err = teamsPoster(ctx, dir, req.Workspace)
		return poster, err
	}
	msg, mine, err := teamsReactTarget(ctx, key, teamsReviewChannels(dir, req.Workspace), open)
	if !mine || err != nil {
		return mine, err
	}
	if poster == nil {
		if _, err := open(); err != nil {
			return true, err
		}
	}
	if err := poster.React(ctx, msg, emoji); err != nil {
		return true, err
	}
	utils.Infof("reacted %s in Teams: %s\n", emoji, msg.Link())
	if utils.JSONOutput {
		utils.PrintJSON(map[string]any{"reacted": emoji, "message": msg.Link()})
	}
	return true, nil
}
