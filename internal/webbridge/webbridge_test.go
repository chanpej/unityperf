package webbridge

import (
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"unityperf/services"
)

type sample struct{ calls int }

func (s *sample) Add(a, b int) int              { s.calls++; return a + b }
func (s *sample) Fail(text string) (int, error) { return 1, errors.New(text) }
func (s *sample) Nothing() error                { return nil }
func (s *sample) Pair() (string, []int)         { return "x", nil }
func (s *sample) Boom()                         { panic("broken") }

func TestCall(t *testing.T) {
	b := New(&sample{})
	id := func(name string) uint32 { return MethodID("unityperf/internal/webbridge.sample." + name) }
	for _, test := range []struct{ method, args, want, failure string }{
		{"Add", "[2,3]", "5", ""},
		{"Add", "[2]", "", "需要 2 个参数"},
		{"Add", `["x",3]`, "", "第 1 个参数无效"},
		{"Fail", `["坏了"]`, "", "坏了"},
		{"Nothing", "[]", "null", ""},
		{"Pair", "[]", `["x",null]`, ""},
		{"Boom", "[]", "", "broken"},
		{"Missing", "[]", "", "桌面版"},
	} {
		got, err := b.Call(id(test.method), []byte(test.args))
		if test.failure != "" {
			if err == nil || !strings.Contains(err.Error(), test.failure) {
				t.Errorf("%s%s: error = %v, want %q", test.method, test.args, err, test.failure)
			}
		} else if err != nil || string(got) != test.want {
			t.Errorf("%s%s = %s, %v, want %s", test.method, test.args, got, err, test.want)
		}
	}
}

// The web viewer imports the generated bindings unchanged.
func TestGeneratedBindingsResolve(t *testing.T) {
	source, err := os.ReadFile("../../frontend/bindings/unityperf/services/perfservice.ts")
	if err != nil {
		t.Fatal(err)
	}
	b := New(new(services.PerfService))
	calls := regexp.MustCompile(`ByID\((\d+)`).FindAllSubmatch(source, -1)
	if len(calls) == 0 {
		t.Fatal("no calls found in the bindings")
	}
	for _, call := range calls {
		id, err := strconv.ParseUint(string(call[1]), 10, 32)
		if err != nil || !b.Has(uint32(id)) {
			t.Errorf("binding %s has no method", call[1])
		}
	}
}
