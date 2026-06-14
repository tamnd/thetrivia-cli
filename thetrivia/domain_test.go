package thetrivia

import (
	"testing"
)

// These tests are offline: they exercise the URI driver's pure string functions
// and configuration helpers, which need no network.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "thetrivia" {
		t.Errorf("Scheme = %q, want thetrivia", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "thetrivia" {
		t.Errorf("Identity.Binary = %q, want thetrivia", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		in  string
		typ string
		id  string
	}{
		// 24-char hex string is a MongoDB ObjectID (question id)
		{"622a1c367cc59eab6f950654", "id", "622a1c367cc59eab6f950654"},
		// anything else is a query
		{"science", "query", "science"},
		{"What is the capital of France?", "query", "What is the capital of France?"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil {
			t.Errorf("Classify(%q) returned error: %v", tc.in, err)
			continue
		}
		if typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q), want (%q, %q)", tc.in, typ, id, tc.typ, tc.id)
		}
	}
}

func TestClassifyEmpty(t *testing.T) {
	_, _, err := Domain{}.Classify("")
	if err == nil {
		t.Error("Classify(\"\") should return an error")
	}
}

func TestLocate(t *testing.T) {
	got, err := Domain{}.Locate("id", "622a1c367cc59eab6f950654")
	want := "https://" + Host + "/v2/questions/622a1c367cc59eab6f950654"
	if err != nil || got != want {
		t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("bogus", "123")
	if err == nil {
		t.Error("Locate with unknown type should return an error")
	}
}

func TestSplitCategories(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"science", []string{"science"}},
		{"science,history", []string{"science", "history"}},
		{" science , history ", []string{"science", "history"}},
		{",science,", []string{"science"}},
	}
	for _, tc := range cases {
		got := splitCategories(tc.in)
		if len(got) != len(tc.want) {
			t.Errorf("splitCategories(%q) = %v, want %v", tc.in, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("splitCategories(%q)[%d] = %q, want %q", tc.in, i, got[i], tc.want[i])
			}
		}
	}
}

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.BaseURL != "https://"+Host {
		t.Errorf("BaseURL = %q, want https://%s", cfg.BaseURL, Host)
	}
	if cfg.Retries != 3 {
		t.Errorf("Retries = %d, want 3", cfg.Retries)
	}
	if cfg.Timeout <= 0 {
		t.Errorf("Timeout = %v, want > 0", cfg.Timeout)
	}
}

func TestWireToQuestion(t *testing.T) {
	w := wireQuestion{
		ID:               "622a1c367cc59eab6f950654",
		Category:         "Science & Nature",
		CorrectAnswer:    "Jurassic",
		IncorrectAnswers: []string{"Triassic", "Cretaceous", "Permian"},
		Difficulty:       "easy",
		IsNiche:          false,
		Tags:             []string{},
	}
	w.Question.Text = "In which time period did the diplodocus live?"

	q := w.toQuestion()
	if q.ID != "622a1c367cc59eab6f950654" {
		t.Errorf("ID = %q", q.ID)
	}
	if q.Question != "In which time period did the diplodocus live?" {
		t.Errorf("Question = %q", q.Question)
	}
	if q.CorrectAnswer != "Jurassic" {
		t.Errorf("CorrectAnswer = %q", q.CorrectAnswer)
	}
	if len(q.IncorrectAnswers) != 3 {
		t.Errorf("IncorrectAnswers len = %d, want 3", len(q.IncorrectAnswers))
	}
	if q.Category != "Science & Nature" {
		t.Errorf("Category = %q", q.Category)
	}
}
