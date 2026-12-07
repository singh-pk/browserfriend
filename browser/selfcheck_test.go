package browser

import "testing"

func TestJudgeSigns(t *testing.T) {
	t.Parallel()
	normal := `{"ua":"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36","wd":false,"plugins":5,"langs":["en-US","en"],"chrome":true}`
	c, err := judgeSigns(normal)
	if err != nil || !c.OK {
		t.Fatalf("normal browser flagged: %+v %v", c, err)
	}
	bot := `{"ua":"Mozilla/5.0 HeadlessChrome/142.0.0.0","wd":true,"plugins":0,"langs":[],"chrome":false}`
	c, _ = judgeSigns(bot)
	if c.OK || !c.Webdriver || !c.Headless || len(c.Problems) != 4 {
		t.Fatalf("automation browser passed: %+v", c)
	}
}
