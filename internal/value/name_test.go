package value

import "testing"

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   Name
		want Name
	}{
		{
			"no particles",
			Name{Family: "Doe", Given: "John"},
			Name{Family: "Doe", Given: "John"},
		},
		{
			"non-dropping particle",
			Name{Family: "van der Berg", Given: "Anna"},
			Name{Family: "Berg", Given: "Anna", NonDroppingParticle: "van der"},
		},
		{
			"particle with apostrophe",
			Name{Family: "d'Alembert", Given: "Jean"},
			Name{Family: "Alembert", Given: "Jean", NonDroppingParticle: "d'"},
		},
		{
			"particle with hyphen",
			Name{Family: "al-Khwarizmi", Given: "Muhammad"},
			Name{Family: "Khwarizmi", Given: "Muhammad", NonDroppingParticle: "al-"},
		},
		{
			"dropping particle",
			Name{Family: "Beethoven", Given: "Ludwig van"},
			Name{Family: "Beethoven", Given: "Ludwig", DroppingParticle: "van"},
		},
		{
			"both particles",
			Name{Family: "la Fontaine", Given: "Jean de"},
			Name{Family: "Fontaine", Given: "Jean", DroppingParticle: "de", NonDroppingParticle: "la"},
		},
		{
			"suffix",
			Name{Family: "King", Given: "Martin Luther, Jr."},
			Name{Family: "King", Given: "Martin Luther", Suffix: "Jr."},
		},
		{
			"comma suffix",
			Name{Family: "King", Given: "Martin Luther,! Jr."},
			Name{Family: "King", Given: "Martin Luther", Suffix: "Jr.", CommaSuffix: true},
		},
		{
			"et al. in given name",
			Name{Family: "Doe", Given: "John, et al."},
			Name{Family: "Doe", Given: "John", DroppingParticle: "et al."},
		},
		{
			// citeproc-js only takes particles that start in lower case,
			// unlike hayagriva's person_non_dropping_initials test, which
			// expects "Von Der" to be a particle.
			"capitalised words are not particles",
			Name{Family: "Von Der Leyen", Given: "Ursula"},
			Name{Family: "Von Der Leyen", Given: "Ursula"},
		},
		{
			"existing particle field is kept",
			Name{Family: "van Gogh", Given: "Vincent", NonDroppingParticle: "van"},
			Name{Family: "van Gogh", Given: "Vincent", NonDroppingParticle: "van"},
		},
		{
			"quoted family name",
			Name{Family: `"van Gogh"`, Given: "Vincent"},
			Name{Family: "van Gogh", Given: "Vincent"},
		},
		{
			"parse-names false",
			Name{Family: "van Gogh", Given: "Vincent", ParseNames: false},
			Name{Family: "van Gogh", Given: "Vincent"},
		},
		{
			"no given name",
			Name{Family: "van Gogh"},
			Name{Family: "van Gogh"},
		},
		{
			"single lower-case given name is not a particle",
			Name{Family: "Doe", Given: "bell"},
			Name{Family: "Doe", Given: "bell"},
		},
		{
			"literal",
			Name{Literal: "World Health Organization"},
			Name{Literal: "World Health Organization"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := tt.in
			if tt.name != "parse-names false" {
				in.ParseNames = true
				tt.want.ParseNames = true
			}
			if got := in.Normalize(); got != tt.want {
				t.Errorf("Normalize(%+v)\n got %+v\nwant %+v", in, got, tt.want)
			}
		})
	}
}

// Ported from hayagriva types/persons.rs person_initials and
// person_middle_initial. hayagriva's None delimiter is "" here.
func TestInitialize(t *testing.T) {
	tests := []struct {
		given, with        string
		initialize, hyphen bool
		want               string
	}{
		{"Courtney Deliah", ".", true, true, "C.D."},
		{"Courtney Deliah", ". ", true, true, "C. D."},
		{"Courtney Deliah", "", true, true, "CD"},
		{"Hans-Joseph", ". ", true, true, "H.-J."},
		{"Hans-Joseph", ".", true, true, "H.-J."},
		{"Hans-Joseph", "", true, true, "H-J"},
		{"Hans-Joseph", ". ", true, false, "H. J."},
		{"Hans-Joseph", ".", true, false, "H.J."},
		{"Hans-Joseph", "", true, false, "HJ"},
		{"James T", ".", false, true, "James T."},
		{"James T", ". ", false, true, "James T."},
		{"James", ".", false, true, "James"},
		// hayagriva gives "J. R. R."; citeproc-js joins initials with the
		// delimiter as given (name_InitialsInitializeFalsePeriod).
		{"J R R", ".", false, true, "J.R.R."},
		// Beyond hayagriva's tests: citeproc-js's rules for existing
		// initials and abbreviations (name_Initials* fixtures).
		{"J.R.R.", ". ", true, true, "J. R. R."},
		{"John", ". ", true, true, "J."},
		{"Émile", ". ", true, true, "É."},
		{"Jean de", ". ", true, true, "J. de"},
		{"", ". ", true, true, ""},
		{"ME", " ", true, true, "M"},
		{"ME.", " ", true, true, "ME"},
		{"Ph. M.E.", "", true, true, "PhME"},
		{"John M.E.", " ", false, true, "John M E"},
		{"ME", ".", false, true, "ME"},
		{"Jean-Pierre", ".", false, true, "Jean-Pierre"},
		{"Guo-ping", "", true, true, "G"},
		{"TSerendorjiin", ".", true, true, "Ts."},
	}
	for _, tt := range tests {
		if got := Initialize(tt.given, tt.with, tt.initialize, tt.hyphen); got != tt.want {
			t.Errorf("Initialize(%q, %q, %v, %v) = %q, want %q", tt.given, tt.with, tt.initialize, tt.hyphen, got, tt.want)
		}
	}
}
