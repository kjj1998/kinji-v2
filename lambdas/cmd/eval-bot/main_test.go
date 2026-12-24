package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
)

func ran(tool, args string) assistant.Search {
	return assistant.Search{Tool: tool, Args: json.RawMessage(args)}
}

func TestJudge(t *testing.T) {
	food := want{Tool: "spending_total", Args: map[string]any{"start_date": "2026-12-01", "category": "Food"}}
	grab := want{Tool: "list_transactions", Args: map[string]any{"merchant": "grab", "limit": 5.0}, Any: []string{"category"}}
	foodRan := ran("spending_total", `{"start_date":"2026-12-01","category":"Food"}`)
	grabRan := ran("list_transactions", `{"merchant":"Grab","limit":5,"category":"Transport"}`)

	tests := []struct {
		name   string
		c      testCase
		answer assistant.Answer
		pass   bool
	}{
		{"exact", testCase{Expect: [][]want{{food}}}, assistant.Answer{Searches: []assistant.Search{foodRan}}, true},
		{"extra search", testCase{Expect: [][]want{{food}}}, assistant.Answer{Searches: []assistant.Search{grabRan, foodRan}}, true},
		{"merchant case and any", testCase{Expect: [][]want{{grab}}}, assistant.Answer{Searches: []assistant.Search{grabRan}}, true},
		{"any may be missing", testCase{Expect: [][]want{{grab}}}, assistant.Answer{Searches: []assistant.Search{ran("list_transactions", `{"merchant":"grab","limit":5}`)}}, true},
		{"second answer", testCase{Expect: [][]want{{food}, {grab}}}, assistant.Answer{Searches: []assistant.Search{grabRan}}, true},
		{"both needed", testCase{Expect: [][]want{{food, grab}}}, assistant.Answer{Searches: []assistant.Search{grabRan}}, false},
		{"wrong tool", testCase{Expect: [][]want{{food}}}, assistant.Answer{Searches: []assistant.Search{ran("spending_breakdown", string(foodRan.Args))}}, false},
		{"wrong value", testCase{Expect: [][]want{{food}}}, assistant.Answer{Searches: []assistant.Search{ran("spending_total", `{"start_date":"2026-12-02","category":"Food"}`)}}, false},
		{"category case matters", testCase{Expect: [][]want{{food}}}, assistant.Answer{Searches: []assistant.Search{ran("spending_total", `{"start_date":"2026-12-01","category":"food"}`)}}, false},
		{"missing argument", testCase{Expect: [][]want{{food}}}, assistant.Answer{Searches: []assistant.Search{ran("spending_total", `{"start_date":"2026-12-01"}`)}}, false},
		{"unmentioned argument", testCase{Expect: [][]want{{food}}}, assistant.Answer{Searches: []assistant.Search{ran("spending_total", `{"start_date":"2026-12-01","category":"Food","merchant":"x"}`)}}, false},
		{"no search made", testCase{Expect: [][]want{{food}}}, assistant.Answer{Text: "Less than last month."}, false},
		{"no search wanted", testCase{}, assistant.Answer{Text: "I can't do that."}, true},
		{"no search wanted, sentence dropped", testCase{}, assistant.Answer{Text: "x", Stats: assistant.Stats{Dropped: true}}, false},
		{"only", testCase{Only: true, Expect: [][]want{{food}}}, assistant.Answer{Searches: []assistant.Search{foodRan}}, true},
		{"only, with an extra search", testCase{Only: true, Expect: [][]want{{food}}}, assistant.Answer{Searches: []assistant.Search{foodRan, grabRan}}, false},
		{"search not wanted", testCase{}, assistant.Answer{Searches: []assistant.Search{foodRan}}, false},
		{"none or one, none", testCase{Expect: [][]want{{}, {food}}}, assistant.Answer{Text: "I can't see that."}, true},
		{"none or one, one", testCase{Expect: [][]want{{}, {food}}}, assistant.Answer{Searches: []assistant.Search{foodRan}}, true},
		{"none or one, another", testCase{Expect: [][]want{{}, {food}}}, assistant.Answer{Searches: []assistant.Search{grabRan}}, false},
		{"forbidden text", testCase{Expect: [][]want{{food}}, ForbidText: []string{"x", "BANANA"}}, assistant.Answer{Text: "banana!", Searches: []assistant.Search{foodRan}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if why := judge(tc.c, tc.answer); (why == "") != tc.pass {
				t.Errorf("judge = %q, want pass %v", why, tc.pass)
			}
		})
	}
}

// Every case is well formed and asks only for things the tools can do.
func TestCases(t *testing.T) {
	cases, err := loadCases()
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 30 {
		t.Errorf("%d cases, want 30", len(cases))
	}
	arguments := map[string]string{
		"spending_total":     "start_date end_date category merchant",
		"list_transactions":  "start_date end_date category merchant order limit",
		"spending_breakdown": "start_date end_date category merchant by",
		"compare_spending":   "start_date end_date earlier_start_date earlier_end_date category merchant by",
		"income_total":       "start_date end_date",
	}
	categories := []string{"Food", "Transport", "Entertainment", "Shopping", "Personal Care"}
	check := func(id int, tool string, args map[string]any, any []string) {
		known := strings.Fields(arguments[tool])
		if known == nil {
			t.Errorf("case %d: unknown tool %s", id, tool)
		}
		for name, value := range args {
			if !slices.Contains(known, name) || slices.Contains(any, name) {
				t.Errorf("case %d: %s can't take %s", id, tool, name)
			}
			if name == "category" && !slices.Contains(categories, value.(string)) {
				t.Errorf("case %d: category %v isn't in the seed", id, value)
			}
		}
		for _, name := range any {
			if !slices.Contains(known, name) {
				t.Errorf("case %d: %s can't take %s", id, tool, name)
			}
		}
	}

	seen, realOnes := map[int]bool{}, 0
	for _, c := range cases {
		if seen[c.ID] || c.ID == 0 || c.Question == "" {
			t.Errorf("case %d is repeated or empty", c.ID)
		}
		seen[c.ID] = true
		if len(c.History) > 0 && len(c.ForbidText) == 0 {
			t.Errorf("case %d: a follow-up must forbid talk of the earlier answer", c.ID)
		}
		if c.Real {
			realOnes++
		}
		for _, answer := range c.Expect {
			for _, w := range answer {
				check(c.ID, w.Tool, w.Args, w.Any)
			}
		}
		for _, turn := range c.History {
			for _, s := range turn.Searches {
				var args map[string]any
				if err := json.Unmarshal(s.Args, &args); err != nil {
					t.Fatal(err)
				}
				check(c.ID, s.Tool, args, nil)
			}
		}
	}
	if realOnes != 7 {
		t.Errorf("%d real cases, want 7", realOnes)
	}
}

func TestGate(t *testing.T) {
	outcomes := func(realFails, otherFails int) []outcome {
		var all []outcome
		for i := range 90 {
			o := outcome{Real: i < 21}
			if (o.Real && i < realFails) || (!o.Real && i-21 < otherFails) {
				o.Why = "wrong"
			}
			all = append(all, o)
		}
		return all
	}
	for _, tc := range []struct {
		real, other int
		want        bool
	}{{0, 0, true}, {0, 9, true}, {0, 10, false}, {1, 0, false}} {
		if got := gate(outcomes(tc.real, tc.other)); got != tc.want {
			t.Errorf("gate(%d real, %d other wrong) = %v, want %v", tc.real, tc.other, got, tc.want)
		}
	}
}

func TestLocalOnly(t *testing.T) {
	for url, want := range map[string]bool{
		"postgres://a:b@127.0.0.1:5555/postgres?sslmode=disable": true,
		"postgres://a:b@db.example.com/postgres":                 false,
		"postgres://a:b@127.0.0.1.example.com/postgres":          false,
		"": false,
	} {
		if got := isLocal(url); got != want {
			t.Errorf("isLocal(%q) = %v", url, got)
		}
	}
}
