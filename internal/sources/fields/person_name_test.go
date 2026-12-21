package fields

import "testing"

func TestSplitPersonName(t *testing.T) {
	for _, tc := range []struct{ name, given, family string }{
		{"Ada Lovelace", "Ada", "Lovelace"},
		{"Lovelace, Ada", "Ada", "Lovelace"},
		{"Plato", "", "Plato"},
		// A generational suffix is not a family name.
		{"Martin Luther King, Jr.", "Martin Luther", "King Jr."},
		{"Martin Luther King Jr.", "Martin Luther", "King Jr."},
		{"King, Martin Luther, Jr.", "Martin Luther", "King Jr."},
		{"Henry Ford III", "Henry", "Ford III"},
		// A group is one name, not a given and a family name.
		{"ATLAS Collaboration", "", "ATLAS Collaboration"},
		{"The Citation Consortium", "", "The Citation Consortium"},
		{"GBD 2019 Diseases and Injuries Collaborators", "", "GBD 2019 Diseases and Injuries Collaborators"},
		{"Cochrane Bias Methods Group", "", "Cochrane Bias Methods Group"},
		// A short name that ends in a common word is more likely a person.
		{"Elizabeth Council", "Elizabeth", "Council"},
		{"Tim Group", "Tim", "Group"},
		{"Council, Elizabeth", "Elizabeth", "Council"},
		{"Elizabeth A. Council", "Elizabeth A.", "Council"},
		{"Tim Group Jr.", "Tim", "Group Jr."},
		// After a lone family name, these letters are initials, not a suffix.
		{"Smith, JR", "JR", "Smith"},
		{"Li, II", "II", "Li"},
	} {
		given, family := SplitPersonName(tc.name)
		if given != tc.given || family != tc.family {
			t.Errorf("SplitPersonName(%q) = (%q, %q), want (%q, %q)", tc.name, given, family, tc.given, tc.family)
		}
	}
}
