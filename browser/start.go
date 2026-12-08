package browser

import (
	"context"
	"slices"
	"time"

	"github.com/chromedp/cdproto/target"

	"github.com/singh-pk/browserfriend/cdp"
)

// Start opens the session's browser for the person, starting it when it is not running, with each of
// urls in a tab in front (a new tab page when there are none). The browser is then the person's:
// Finish leaves it open.
func Start(config Config, urls []string) error {
	webSocket, err := Ensure(config)
	if err != nil {
		return err
	}

	session := readSession(config)
	if session.webSocket != webSocket { // not the launch recorded: nothing is known of how it started
		session = record{webSocket: webSocket}
	}

	session.person = true
	if err := recordSession(config, session); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	connection, err := control(ctx, webSocket)
	if err != nil {
		return err
	}
	defer connection.Close()

	if len(urls) == 0 {
		urls = []string{"chrome://newtab/"}
	}

	for _, address := range urls {
		var created struct {
			TargetID target.ID `json:"targetId"`
		}
		if err := connection.Call(ctx, "Target.createTarget", map[string]any{"url": address}, &created); err != nil {
			return err
		}

		if err := connection.Park(ctx, created.TargetID); err != nil {
			return err
		}
	}

	return nil
}

// blank are the pages that hold nothing for the person.
var blank = map[string]bool{"about:blank": true, "chrome://newtab/": true, "chrome://new-tab-page/": true}

// Finish ends a process's work in the session's browser. It closes the tabs connection's registry holds
// (not parked ones, see cdp.Browser.Park), then the browser itself when Ensure started it and no page is
// left for the person. A browser the person asked for (Start), or another browser on the port, stays.
// closed reports the browser closed.
func Finish(ctx context.Context, config Config, connection *cdp.Browser) (closed bool, err error) {
	closing := cdp.CloseOpened(ctx, connection)

	if readSession(config).person {
		return false, nil
	}

	if _, err := Owned(config); err != nil {
		return false, nil
	}

	var targets struct {
		TargetInfos []struct {
			TargetID target.ID `json:"targetId"`
			Type     string    `json:"type"`
			URL      string    `json:"url"`
		} `json:"targetInfos"`
	}
	if err := connection.Call(ctx, "Target.getTargets", nil, &targets); err != nil {
		return false, err
	}

	for _, info := range targets.TargetInfos {
		if info.Type == "page" && !blank[info.URL] && !slices.Contains(closing, info.TargetID) {
			return false, nil
		}
	}

	return true, Close(config)
}
