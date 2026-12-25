package value

import "testing"

func TestDateFromParts(t *testing.T) {
	tests := []struct {
		name  string
		parts [][]int
		want  Date
		ok    bool
	}{
		{"year", [][]int{{2006}}, Date{Start: DatePart{Year: 2006}}, true},
		{"full", [][]int{{1965, 6, 1}}, Date{Start: DatePart{1965, 6, 1}}, true},
		{"range", [][]int{{1987, 8, 3}, {2003, 10, 23}},
			Date{Start: DatePart{1987, 8, 3}, End: DatePart{2003, 10, 23}, Range: true}, true},
		{"same start and end", [][]int{{2000}, {2000}}, Date{Start: DatePart{Year: 2000}}, true},
		{"open range", [][]int{{2000}, {0}}, Date{Start: DatePart{Year: 2000}, Range: true}, true},
		{"open range, empty", [][]int{{2000}, {}}, Date{Start: DatePart{Year: 2000}, Range: true}, true},
		{"season 13-16", [][]int{{2000, 14}}, Date{Start: DatePart{Year: 2000}, Season: 2}, true},
		{"season 21-24", [][]int{{2000, 24}}, Date{Start: DatePart{Year: 2000}, Season: 4}, true},
		{"negative year", [][]int{{-44, 3, 15}}, Date{Start: DatePart{-44, 3, 15}}, true},
		{"day ignored without month", [][]int{{2000, 0, 5}}, Date{Start: DatePart{Year: 2000}}, true},
		{"no parts", nil, Date{}, false},
		{"empty", [][]int{{}}, Date{}, false},
		{"bad month", [][]int{{2000, 25}}, Date{}, false},
		{"season 17-20 (citeproc-js)", [][]int{{2000, 17}}, Date{Start: DatePart{Year: 2000}, Season: 1}, true},
		{"bad day", [][]int{{2000, 1, 40}}, Date{}, false},
		{"three dates", [][]int{{2000}, {2001}, {2002}}, Date{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := DateFromParts(tt.parts)
			if ok != tt.ok || got != tt.want {
				t.Errorf("DateFromParts(%v) = %+v, %v; want %+v, %v", tt.parts, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestParseRawDate(t *testing.T) {
	tests := []struct {
		in   string
		want Date
		ok   bool
	}{
		{"2020", Date{Start: DatePart{Year: 2020}}, true},
		{"2020-05", Date{Start: DatePart{2020, 5, 0}}, true},
		{"2020-05-17", Date{Start: DatePart{2020, 5, 17}}, true},
		{" 1859 ", Date{Start: DatePart{Year: 1859}}, true},
		{"2020-22", Date{Start: DatePart{Year: 2020}, Season: 2}, true},
		{"2020/2021", Date{Start: DatePart{Year: 2020}, End: DatePart{Year: 2021}, Range: true}, true},
		{"2020-01-02/2020-02-03", Date{Start: DatePart{2020, 1, 2}, End: DatePart{2020, 2, 3}, Range: true}, true},
		{"2020/", Date{Start: DatePart{Year: 2020}, Range: true}, true},
		{"2020/..", Date{Start: DatePart{Year: 2020}, Range: true}, true},
		{"1900~", Date{Start: DatePart{Year: 1900}, Circa: true}, true},
		{"1900?", Date{Start: DatePart{Year: 1900}, Circa: true}, true},
		{"-0044-03-15", Date{Start: DatePart{-44, 3, 15}}, true},
		{"2016-05-18T09:05:31Z", Date{Start: DatePart{2016, 5, 18}}, true},
		{"2016-05T09", Date{}, false},
		{"", Date{}, false},
		{"June 1, 1965", Date{}, false},
		{"Spring 2000", Date{}, false},
		{"2020-13-40", Date{}, false},
		{"2020-123", Date{}, false},
		{"2020-21-05", Date{}, false},
		{"2020-1-2-3", Date{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := ParseRawDate(tt.in)
			if ok != tt.ok || got != tt.want {
				t.Errorf("ParseRawDate(%q) = %+v, %v; want %+v, %v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestDatePartCompare(t *testing.T) {
	tests := []struct {
		a, b DatePart
		want int
	}{
		{DatePart{Year: 2000}, DatePart{Year: 2001}, -1},
		{DatePart{Year: 2000}, DatePart{2000, 1, 0}, -1},
		{DatePart{2000, 5, 2}, DatePart{2000, 5, 1}, 1},
		{DatePart{2000, 5, 2}, DatePart{2000, 5, 2}, 0},
	}
	for _, tt := range tests {
		if got := tt.a.Compare(tt.b); got != tt.want {
			t.Errorf("%+v.Compare(%+v) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
