package clientPdf

import (
	"Quote/db/entity/entities/apertureEntity"
	"Quote/db/entity/entities/colorEntity"
	"Quote/db/entity/entities/glassEntity"
	"Quote/db/entity/entities/profileEntity"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkuHeading(t *testing.T) {
	aperture := apertureEntity.New()
	aperture.ID = 1234
	aperture.UnitName, aperture.UnitNumber = "Window", 7

	aperture.Facade = "Living Room"
	if got, want := skuHeading(aperture), "SKU : Window 7 - Living Room - 1234"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// The value of the SKUCODE column in section 2 is the same without the "SKU : " at the start
	if got, want := skuValue(aperture), "Window 7 - Living Room - 1234"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// No room (or only spaces): the room is left out
	for _, room := range []string{"", "   "} {
		aperture.Facade = room
		if got, want := skuHeading(aperture), "SKU : Window 7 - 1234"; got != want {
			t.Fatalf("room %q: got %q, want %q", room, got, want)
		}
		if got, want := skuValue(aperture), "Window 7 - 1234"; got != want {
			t.Fatalf("room %q: got %q, want %q", room, got, want)
		}
	}
}

func TestSection2Columns(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext is not available")
	}

	aperture := apertureEntity.New()
	aperture.ID, aperture.Quantity = 2457, 1
	aperture.UnitName, aperture.Facade = "Door", "Kitchen"
	aperture.Comment, aperture.NetDescription = "Check the frame", "Fixed net"
	aperture.Profile = &profileEntity.ProfileEntity{FriendlyName: "Prof"}
	aperture.Glass = &glassEntity.GlassEntity{GlazingStructure: "4-12-4"}
	aperture.Color = &colorEntity.ColorEntity{FriendlyName: "White"}

	out, err := generateSection2([]*apertureEntity.ApertureEntity{aperture})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "section2.pdf")
	if err := os.WriteFile(file, out, 0644); err != nil {
		t.Fatal(err)
	}
	extracted, err := exec.Command("pdftotext", "-layout", file, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	text := string(extracted)

	// The headings, in order: SKUCODE and Comment replace "Original Request (Superseded)", Insect Screen type follows Glass,
	// and there is no Aperture Reference column
	last := -1
	for _, heading := range []string{"Unit", "SKUCODE", "Comment", "Type / System", "Glass", "Insect Screen type", "UNIT", "TOTAL PRICE"} {
		at := strings.Index(text, heading)
		if at < 0 || at < last {
			t.Fatalf("heading %q is missing or out of order in:\n%s", heading, text)
		}
		last = at
	}
	if strings.Contains(text, "SKU :") {
		t.Fatalf("the SKUCODE value must not start with \"SKU : \":\n%s", text)
	}
	if strings.Contains(text, "Aperture Reference") {
		t.Fatalf("the Aperture Reference column is still there:\n%s", text)
	}
	if strings.Contains(text, "Original Request") || strings.Contains(text, "Superseded") {
		t.Fatalf("the old heading is still there:\n%s", text)
	}

	// The values: the SKU (a long value wraps over several lines in its cell, so it is checked piece by piece),
	// the aperture's comment and the description of its nets
	for _, value := range []string{"Door", "Kitchen", "2457", "Check the frame", "Fixed net"} {
		if !strings.Contains(text, value) {
			t.Fatalf("value %q is missing in:\n%s", value, text)
		}
	}
}

func TestSkuValueLeavesOutEmptyParts(t *testing.T) {
	aperture := apertureEntity.New()
	aperture.ID = 2457

	cases := []struct {
		unitName string
		unitNo   int
		room     string
		want     string
	}{
		{"Door", 3, "Kitchen", "Door 3 - Kitchen - 2457"},
		{"Door", 0, "Kitchen", "Door - Kitchen - 2457"},
		{"Door", 0, "", "Door - 2457"},
		{"Door", 0, "   ", "Door - 2457"},
		{"", 0, "Kitchen", "Kitchen - 2457"},
		{"", 0, "", "2457"},     // neither: no dash at all
		{"  ", 0, "  ", "2457"}, // only spaces
	}
	for _, c := range cases {
		aperture.UnitName, aperture.UnitNumber, aperture.Facade = c.unitName, c.unitNo, c.room
		if got := skuValue(aperture); got != c.want {
			t.Errorf("unit %q %d, room %q: got %q, want %q", c.unitName, c.unitNo, c.room, got, c.want)
		}
	}

	// The section 3 heading builds on it
	aperture.UnitName, aperture.UnitNumber, aperture.Facade = "", 0, ""
	if got, want := skuHeading(aperture), "SKU : 2457"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
