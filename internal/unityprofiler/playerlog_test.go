package unityprofiler

import (
	"strings"
	"testing"
)

func TestPlayerLogKeepsLongStack(t *testing.T) {
	text := "message\n" + strings.Repeat("Game.Hud:Update()\n", 400)
	body := append([]byte(forwardedLogEnvelope), 0)
	body = append(body, []byte(text)...)
	calls := 0
	dispatchPlayerLog(Message{Body: body}, func(level, got string) {
		calls++
		if level != "Error" || got != text {
			t.Fatal("stack truncated or changed")
		}
	})
	if calls != 1 {
		t.Fatal(calls)
	}
}
