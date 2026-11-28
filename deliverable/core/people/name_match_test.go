package people

import "testing"

func TestEditDistance(t *testing.T) {
	for _, c := range []struct {
		a, b string
		max  int
		want int
	}{
		{"kitten", "sitting", 3, 3},
		{"kitten", "sitting", 1, 2},
		{"abcd", "abdc", 2, 1},
		{"žena", "zena", 1, 1},
		{"same", "same", 0, 0},
	} {
		if got := editDistance(c.a, c.b, c.max); got != c.want {
			t.Errorf("editDistance(%q, %q, %d) = %d, want %d", c.a, c.b, c.max, got, c.want)
		}
	}
}

func TestFoldedNameMatcherKeepsTyposOutOfIdentifiers(t *testing.T) {
	for _, test := range []struct {
		name, query string
		want        NameMatch
	}{
		{"Nádja Ford", "Nadja Ford", NameExact},
		{"Nádja Ford", "Nad", NamePrefix},
		{"Nádja Ford", "Ford Nad", NameWordPrefix},
		{"Nádja Ford", "Ford Ndaja", NameTypo},
		{"Nádja Ford", "Nadja Smth", NameNoMatch},
		{"nadja@example.com", "ndaja", NameNoMatch},
		{"Nadja", "@ndaja", NameNoMatch},
		{"nadja8234", "ndaja", NameNoMatch},
		{"nadja@example.com", "nadja@", NamePrefix},
	} {
		if got := MatchFoldedName(Fold(test.name), Fold(test.query)); got != test.want {
			t.Errorf("match %q against %q: got %d, want %d", test.name, test.query, got, test.want)
		}
	}
}
