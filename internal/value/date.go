package value

import (
	"strconv"
	"strings"
)

// DatePart is one end of a date: a year with an optional month and day.
// Month and Day are 1-based; 0 means absent.
type DatePart struct {
	Year  int
	Month int
	Day   int
}

// IsZero reports whether p holds no date (the open end of a range).
func (p DatePart) IsZero() bool { return p == DatePart{} }

// Compare orders date parts chronologically; absent months and days sort
// before present ones. It returns -1, 0 or +1.
func (p DatePart) Compare(o DatePart) int {
	for _, d := range [3]int{p.Year - o.Year, p.Month - o.Month, p.Day - o.Day} {
		switch {
		case d < 0:
			return -1
		case d > 0:
			return 1
		}
	}
	return 0
}

// Date is a CSL date variable. It is either structured (Start, and End for
// a range) or, when Literal is set, a string rendered as is.
//
// hayagriva's Date has no ranges or literals (port-map §9, #8 and #9); this
// type adds both.
type Date struct {
	Start DatePart
	End   DatePart // the end of a range; zero for an open range
	Range bool     // End is meaningful
	// Season is 1–4 (spring, summer, autumn, winter) or 0. It comes from the
	// CSL-JSON "season" field or from a month of 13–16 or 21–24.
	Season int
	// EndSeason is the season of End, like Season.
	EndSeason int
	Circa     bool
	Literal   string
}

// IsZero reports whether d holds no date at all.
func (d Date) IsZero() bool { return d == Date{} }

// DateFromParts builds a date from CSL-JSON "date-parts": one or two arrays
// of year, month and day. Seasons given as months 13–16 or 21–24 move to
// Season. It returns false if there is no usable year.
func DateFromParts(parts [][]int) (Date, bool) {
	if len(parts) == 0 || len(parts) > 2 || len(parts[0]) == 0 {
		return Date{}, false
	}
	var d Date
	var ok bool
	if d.Start, d.Season, ok = partFromInts(parts[0]); !ok {
		return Date{}, false
	}
	if len(parts) == 2 {
		d.Range = true
		// [[2000], [0]] and [[2000], []] are open ranges.
		if open := len(parts[1]) == 0 || (len(parts[1]) == 1 && parts[1][0] == 0); !open {
			if d.End, d.EndSeason, ok = partFromInts(parts[1]); !ok {
				return Date{}, false
			}
		}
		if d.End == d.Start && d.EndSeason == d.Season {
			d.Range, d.End = false, DatePart{}
		}
	}
	return d, true
}

func partFromInts(v []int) (DatePart, int, bool) {
	var p DatePart
	season := 0
	if len(v) > 3 {
		v = v[:3]
	}
	p.Year = v[0]
	if len(v) > 1 {
		switch m := v[1]; {
		case m >= 1 && m <= 12:
			p.Month = m
		case m >= 13 && m <= 16:
			season = m - 12
		case m >= 17 && m <= 20:
			// citeproc-js also reads 17-20 as seasons.
			season = m - 16
		case m >= 21 && m <= 24:
			season = m - 20
		case m == 0:
		default:
			return DatePart{}, 0, false
		}
	}
	if len(v) > 2 && p.Month != 0 {
		if dd := v[2]; dd >= 1 && dd <= 31 {
			p.Day = dd
		} else if dd != 0 {
			return DatePart{}, 0, false
		}
	}
	return p, season, true
}

// ParseRawDate parses a CSL-JSON "raw" date in the ISO 8601 / EDTF forms
// that CSL-JSON producers write: "2020", "2020-05", "2020-05-17", seasons
// as "2020-21".."2020-24", ranges "2020/2021" and open ranges "2020/" or
// "2020/..", negative years, and a trailing "~", "?" or "%" for circa. A
// time of day after a full date ("2016-05-18T09:05:31Z") is ignored.
//
// Natural-language dates ("June 1, 1965", "Spring 2000"), which citeproc-js
// also parses, are not supported yet; it returns false for them and callers
// keep the string as a literal.
func ParseRawDate(s string) (Date, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Date{}, false
	}
	var d Date
	start, end, isRange := strings.Cut(s, "/")
	var ok bool
	if d.Start, d.Season, d.Circa, ok = parseISOPart(start); !ok {
		return Date{}, false
	}
	if isRange {
		d.Range = true
		if end = strings.TrimSpace(end); end != "" && end != ".." {
			var circa bool
			if d.End, d.EndSeason, circa, ok = parseISOPart(end); !ok {
				return Date{}, false
			}
			d.Circa = d.Circa || circa
		}
	}
	return d, true
}

func parseISOPart(s string) (p DatePart, season int, circa bool, ok bool) {
	s = strings.TrimSpace(s)
	if t := strings.TrimRight(s, "~?%"); t != s {
		circa, s = true, t
	}
	if date, _, hasTime := strings.Cut(s, "T"); hasTime && strings.Count(date, "-") == 2 {
		s = date
	}
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	fields := strings.Split(s, "-")
	if len(fields) > 3 {
		return DatePart{}, 0, false, false
	}
	ints := make([]int, len(fields))
	for i, f := range fields {
		if f == "" || !isASCIIDigits(f) || (i > 0 && len(f) > 2) {
			return DatePart{}, 0, false, false
		}
		ints[i], _ = strconv.Atoi(f)
	}
	if neg {
		ints[0] = -ints[0]
	}
	p, season, ok = partFromInts(ints)
	if ok && len(ints) > 2 && p.Day == 0 {
		ok = false // a day without a month, as in "2020-21-05"
	}
	return p, season, circa, ok
}
