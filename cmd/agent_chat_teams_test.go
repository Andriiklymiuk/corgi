package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"andriiklymiuk/corgi/utils/agent/watch"
)

type fakeTeamsFinder struct {
	asked []string
	found bool
}

func (f *fakeTeamsFinder) FindPost(_ context.Context, ch watch.TeamsChannel, pull string) (watch.TeamsMessage, bool, error) {
	f.asked = append(f.asked, ch.Channel+" "+pull)
	return watch.TeamsMessage{Team: ch.Team, Channel: ch.Channel, ID: "42"}, f.found, nil
}

func TestTeamsReactTarget(t *testing.T) {
	channel := "https://teams.microsoft.com/l/channel/19%3Aabc%40thread.tacv2/Code%20Review?groupId=team-1"
	pull := "https://gitlab.com/acme/api/-/merge_requests/5"
	ctx := context.Background()
	never := func() (teamsFinder, error) { t.Fatal("no sign-in is needed here"); return nil, nil }

	msg, mine, err := teamsReactTarget(ctx, "https://teams.microsoft.com/l/message/19%3Aabc%40thread.tacv2/7?groupId=team-1", nil, never)
	if err != nil || !mine || msg.ID != "7" {
		t.Fatalf("a Teams message link names the post: %+v %v %v", msg, mine, err)
	}
	if _, mine, _ := teamsReactTarget(ctx, pull, nil, never); mine {
		t.Fatal("without a Teams review channel a pull link stays with Slack")
	}
	if _, mine, _ := teamsReactTarget(ctx, "slack:C0RE:1726000400.000100", []string{channel}, never); mine {
		t.Fatal("a Slack event key stays with Slack")
	}

	finder := &fakeTeamsFinder{found: true}
	msg, mine, err = teamsReactTarget(ctx, pull, []string{channel}, func() (teamsFinder, error) { return finder, nil })
	if err != nil || !mine || msg.ID != "42" || len(finder.asked) != 1 || finder.asked[0] != "19:abc@thread.tacv2 "+pull {
		t.Fatalf("pull link = %+v %v %v, asked %v", msg, mine, err, finder.asked)
	}

	_, mine, err = teamsReactTarget(ctx, pull, []string{channel}, func() (teamsFinder, error) { return &fakeTeamsFinder{}, nil })
	if !mine || err == nil || !strings.Contains(err.Error(), "acme/api!5") {
		t.Fatalf("a post that is not there must name the pull request, got %v", err)
	}
	_, mine, err = teamsReactTarget(ctx, pull, []string{"#code-review"}, func() (teamsFinder, error) { return finder, nil })
	if !mine || err == nil || !strings.Contains(err.Error(), "link of the channel") {
		t.Fatalf("a channel name is not a link, got %v", err)
	}
	_, mine, err = teamsReactTarget(ctx, pull, []string{channel}, func() (teamsFinder, error) { return nil, watch.ErrNoTeamsToken })
	if !mine || !errors.Is(err, watch.ErrNoTeamsToken) {
		t.Fatalf("no sign-in must say how to sign in, got %v", err)
	}
}

func TestTeamsReviewChannelFlagKeepsBothChats(t *testing.T) {
	link := "https://teams.microsoft.com/l/channel/19%3Aabc%40thread.tacv2/Code%20Review?groupId=team-1"
	flags := func(args ...string) *pflag.FlagSet {
		f := pflag.NewFlagSet("enable", pflag.ContinueOnError)
		f.Bool("mentions", false, "")
		f.StringSlice("channel", nil, "")
		f.StringSlice(reviewChannelFlag, nil, "")
		f.StringSlice(teamsReviewChannelFlag, nil, "")
		f.StringSlice("trust", nil, "")
		f.String(postToFlag, "", "")
		f.String(replyAsFlag, "", "")
		f.Bool(reviewRepliesFlag, false, "")
		f.StringSlice(reviewSkipFlag, nil, "")
		if err := f.Parse(args); err != nil {
			t.Fatal(err)
		}
		return f
	}

	onlyTeams, err := chatFromFlags(flags("--"+teamsReviewChannelFlag, link), nil)
	if err != nil || onlyTeams.Slack != nil || onlyTeams.Teams == nil || onlyTeams.Teams.ReviewChannels[0] != link {
		t.Fatalf("a Teams channel alone must not switch Slack on: %+v %v", onlyTeams, err)
	}
	withSlack, err := chatFromFlags(flags("--mentions"), onlyTeams)
	if err != nil || withSlack.Slack == nil || !withSlack.Slack.Mentions || withSlack.Teams == nil {
		t.Fatalf("a Slack flag later must keep the Teams channel: %+v %v", withSlack, err)
	}
	again, err := chatFromFlags(flags("--"+teamsReviewChannelFlag, link), withSlack)
	if err != nil || again.Slack == nil || !again.Slack.Mentions {
		t.Fatalf("a Teams flag later must keep Slack: %+v %v", again, err)
	}
	if _, err := chatFromFlags(flags("--"+teamsReviewChannelFlag, "#code-review"), nil); err == nil {
		t.Fatal("a channel name is not a link")
	}
}
