package api

import "testing"

func TestMacProviderLoginPolicy(t *testing.T) {
	for _, test := range []struct {
		network string
		flow    string
		want    string
	}{
		{"linkedin", "", "cookies"},
		{"linkedin", "cookies", "cookies"},
		{"linkedin", "password", "password"},
		{"googlechat", "", "paste"},
		{"googlechat", "paste", "paste"},
	} {
		got, err := macLoginFlow(test.network, test.flow)
		if err != nil || got != test.want {
			t.Errorf("%s %q: got %q, %v, want %q", test.network, test.flow, got, err, test.want)
		}
	}
	if _, err := macLoginFlow("googlechat", "cookies"); err == nil {
		t.Fatal("Mac accepted Google's embedded cookie sign-in")
	}
}
