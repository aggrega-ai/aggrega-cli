// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package docsplice

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpliceAppendsWhenMarkersAbsent(t *testing.T) {
	got, err := Splice("curated prose\n", "id1", "generated")
	if err != nil {
		t.Fatalf("splice: %v", err)
	}
	want := "curated prose\n\n<!-- BEGIN GENERATED: id1 -->\ngenerated\n<!-- END GENERATED: id1 -->\n"
	if got != want {
		t.Fatalf("append mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestSpliceIsIdempotent(t *testing.T) {
	first, err := Splice("curated\n", "id1", "gen v1")
	if err != nil {
		t.Fatalf("first splice: %v", err)
	}
	second, err := Splice(first, "id1", "gen v1")
	if err != nil {
		t.Fatalf("second splice: %v", err)
	}
	if first != second {
		t.Fatalf("splice not idempotent:\n first  %q\n second %q", first, second)
	}
}

func TestSpliceRefreshesInPlaceAndPreservesSurroundingProse(t *testing.T) {
	page := "# Title\n\nintro\n\n<!-- BEGIN GENERATED: id1 -->\nold\n<!-- END GENERATED: id1 -->\n\ntrailing curated section\n"
	got, err := Splice(page, "id1", "new content")
	if err != nil {
		t.Fatalf("splice: %v", err)
	}
	if !strings.Contains(got, "# Title\n\nintro\n") {
		t.Errorf("leading prose lost:\n%s", got)
	}
	if !strings.Contains(got, "\n\ntrailing curated section\n") {
		t.Errorf("trailing prose lost:\n%s", got)
	}
	if strings.Contains(got, "old") {
		t.Errorf("stale generated content retained:\n%s", got)
	}
	if !strings.Contains(got, "\nnew content\n") {
		t.Errorf("new generated content missing:\n%s", got)
	}
}

func TestSpliceRejectsUnbalancedMarkers(t *testing.T) {
	if _, err := Splice("<!-- BEGIN GENERATED: id1 -->\nx\n", "id1", "y"); err == nil {
		t.Fatal("expected error for missing end marker")
	}
	if _, err := Splice("<!-- END GENERATED: id1 -->\n", "id1", "y"); err == nil {
		t.Fatal("expected error for missing begin marker")
	}
}

// TestSpliceRejectsReversedMarkers covers the third refusal, which the splice
// tests inherited from their previous home did not reach: markers present but in
// the wrong order. Without it, the reversed-order branch is unexercised, and a
// refusal nobody has watched fire is not known to fire.
func TestSpliceRejectsReversedMarkers(t *testing.T) {
	page := "<!-- END GENERATED: id1 -->\nbody\n<!-- BEGIN GENERATED: id1 -->\n"
	if _, err := Splice(page, "id1", "y"); err == nil {
		t.Fatal("expected error when the end marker precedes the begin marker")
	}
}

// TestWriteFileSkipsAnIdenticalWrite pins the no-op property the freshness stamps
// depend on: regenerating identical content must leave the file untouched, so a
// gate keyed on the page's modification time does not invalidate itself.
func TestWriteFileSkipsAnIdenticalWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "page.md")
	initial := "<!-- BEGIN GENERATED: id1 -->\nsame\n<!-- END GENERATED: id1 -->\n"
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	changed, err := WriteFile(path, initial, "id1", "same")
	if err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if changed {
		t.Error("identical content reported as changed")
	}

	changed, err = WriteFile(path, initial, "id1", "different")
	if err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if !changed {
		t.Error("differing content reported as unchanged")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if !strings.Contains(string(got), "\ndifferent\n") {
		t.Errorf("new content not written:\n%s", got)
	}
}

func TestSpliceRefusesRepeatedRegionID(t *testing.T) {
	pair := func(body string) string {
		return "<!-- BEGIN GENERATED: id1 -->\n" + body + "\n<!-- END GENERATED: id1 -->\n"
	}
	cases := map[string]string{
		"two complete pairs": pair("first") + "\ncurated\n\n" + pair("second"),
		"begin marker twice": pair("first") + "\n<!-- BEGIN GENERATED: id1 -->\n",
		"end marker twice":   pair("first") + "\n<!-- END GENERATED: id1 -->\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := Splice(content, "id1", "new")
			if err == nil {
				t.Fatalf("splice of a repeated id returned nil error; output %q", got)
			}
			if !strings.Contains(err.Error(), "id1") || !strings.Contains(err.Error(), "more than once") {
				t.Fatalf("error %q does not name the id and %q", err, "more than once")
			}
			if got != "" {
				t.Fatalf("refused splice returned content %q, want empty", got)
			}
		})
	}
}

// TestSpliceLeavesASecondDistinctRegionIntact is the control for the refusal
// above: a page carrying one pair of id1 and one pair of id2 splices id1
// without complaint and keeps id2, so the refusal is keyed on a repeated id and
// not on the presence of several regions.
func TestSpliceLeavesASecondDistinctRegionIntact(t *testing.T) {
	page := "<!-- BEGIN GENERATED: id1 -->\nold\n<!-- END GENERATED: id1 -->\n\n" +
		"<!-- BEGIN GENERATED: id2 -->\nother\n<!-- END GENERATED: id2 -->\n"
	got, err := Splice(page, "id1", "new")
	if err != nil {
		t.Fatalf("splice of a page with a distinct second region: %v", err)
	}
	if !strings.Contains(got, "\nnew\n") || !strings.Contains(got, "\nother\n") {
		t.Fatalf("splice lost content:\n%s", got)
	}
}

// TestWriteRegionsLeavesAPageUntouchedWhenALaterRegionIsRefused pins the page
// level of the refusal: the first region of the page is spliceable and the
// second id is doubled, and the page must stay byte-identical rather than carry
// the first region's update.
func TestWriteRegionsLeavesAPageUntouchedWhenALaterRegionIsRefused(t *testing.T) {
	pair := func(id, body string) string {
		return "<!-- BEGIN GENERATED: " + id + " -->\n" + body + "\n<!-- END GENERATED: " + id + " -->\n"
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "page.md")
	initial := pair("a", "old a") + "\n" + pair("b", "old b") + "\n" + pair("b", "dup b")
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	_, err := WriteRegions([]Edit{{path, "a", "new a"}, {path, "b", "new b"}})
	if err == nil {
		t.Fatal("WriteRegions accepted a page whose second region id is doubled")
	}
	if !strings.Contains(err.Error(), `"b"`) || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("error %q does not name the id \"b\" and %q", err, "more than once")
	}
	got, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("read back: %v", rerr)
	}
	if string(got) != initial {
		t.Fatalf("refused run changed the page:\n%s", got)
	}
}

// TestWriteRegionsWritesOnlyChangedPages checks the success path: every region
// of a page lands in one write, and an unchanged page is not reported.
func TestWriteRegionsWritesOnlyChangedPages(t *testing.T) {
	pair := func(id, body string) string {
		return "<!-- BEGIN GENERATED: " + id + " -->\n" + body + "\n<!-- END GENERATED: " + id + " -->\n"
	}
	dir := t.TempDir()
	one := filepath.Join(dir, "one.md")
	two := filepath.Join(dir, "two.md")
	if err := os.WriteFile(one, []byte(pair("a", "old a")+pair("b", "old b")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(two, []byte(pair("c", "same")), 0o644); err != nil {
		t.Fatal(err)
	}
	written, err := WriteRegions([]Edit{{one, "a", "new a"}, {two, "c", "same"}, {one, "b", "new b"}})
	if err != nil {
		t.Fatalf("WriteRegions: %v", err)
	}
	if len(written) != 1 || written[0] != one {
		t.Fatalf("written = %v, want only %s", written, one)
	}
	got, _ := os.ReadFile(one)
	if !strings.Contains(string(got), "\nnew a\n") || !strings.Contains(string(got), "\nnew b\n") {
		t.Fatalf("a region was dropped:\n%s", got)
	}
}

// TestWriteRegionsLeavesEarlierPagesUntouchedWhenALaterPageIsRefused pins the
// run level of the refusal: the first page splices cleanly and the second
// page's region id is doubled, so the first page must stay as it was found
// rather than carry an update from a run that then refused.
func TestWriteRegionsLeavesEarlierPagesUntouchedWhenALaterPageIsRefused(t *testing.T) {
	pair := func(id, body string) string {
		return "<!-- BEGIN GENERATED: " + id + " -->\n" + body + "\n<!-- END GENERATED: " + id + " -->\n"
	}
	dir := t.TempDir()
	first := filepath.Join(dir, "first.md")
	second := filepath.Join(dir, "second.md")
	firstInitial := pair("a", "old a")
	secondInitial := pair("b", "old b") + "\n" + pair("b", "dup b")
	if err := os.WriteFile(first, []byte(firstInitial), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte(secondInitial), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := WriteRegions([]Edit{{first, "a", "new a"}, {second, "b", "new b"}})
	if err == nil {
		t.Fatal("WriteRegions accepted a run whose second page doubles a region id")
	}
	if !strings.Contains(err.Error(), `"b"`) || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("error %q does not name the id \"b\" and %q", err, "more than once")
	}
	for path, want := range map[string]string{first: firstInitial, second: secondInitial} {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s changed by a refused run:\n%s", filepath.Base(path), got)
		}
	}
}
