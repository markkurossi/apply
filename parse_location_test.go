//
// Copyright (c) 2026 Markku Rossi
//
// All rights reserved.
//

package main

import (
	"testing"
)

var parseLocationTests = []struct {
	loc    string
	parsed *ScmToolLocation
}{
	{
		loc: "foo.scm:42",
		parsed: &ScmToolLocation{
			Source: "foo.scm",
			Line:   42,
		},
	},
	{
		loc: "foo.scm:42:foo",
	},
	{
		loc: "foo.scm:1:2",
		parsed: &ScmToolLocation{
			Source: "foo.scm",
			Line:   1,
			Column: 2,
		},
	},
	{
		loc: "c:\\source\\foo.scm:1:2",
		parsed: &ScmToolLocation{
			Source: "c:\\source\\foo.scm",
			Line:   1,
			Column: 2,
		},
	},
}

func TestParseLocation(t *testing.T) {
	for _, test := range parseLocationTests {
		loc := parseLocation(test.loc)
		if loc == nil && test.parsed == nil {
			continue
		}
		if loc != nil && test.parsed != nil {
			if loc.Source != test.parsed.Source {
				t.Errorf("source: %v != %v", loc.Source, test.parsed.Source)
			}
			if loc.Line != test.parsed.Line {
				t.Errorf("line: %v != %v", loc.Line, test.parsed.Line)
			}
			if loc.Column != test.parsed.Column {
				t.Errorf("column: %v != %v", loc.Column, test.parsed.Column)
			}
		} else {
			t.Errorf("loc %v: got %v, expected %v", test.loc, loc, test.parsed)
		}
	}
}
