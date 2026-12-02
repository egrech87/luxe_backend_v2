package excelUtils

import "testing"

func TestGroupThousands(t *testing.T) {
	for number, want := range map[string]string{"0": "0", "999": "999", "1000": "1,000", "1234567.5": "1,234,567.5", "-1234.25": "-1,234.25", "12.5": "12.5"} {
		if got := groupThousands(number); got != want {
			t.Errorf("groupThousands(%q) = %q, want %q", number, got, want)
		}
	}
}

func TestDisplayLength(t *testing.T) {
	for _, c := range []struct {
		cell Cell
		want int
	}{
		{TextCell("Master Bedroom"), 14},
		{TextCell("Ünïcode"), 7}, // characters, not bytes
		{MoneyCell(1234567.891), len("1,234,567.89")},
		{TwoDpCell(12.5), len("12.50")},
		{ThousandsCell(2000), len("2,000")},
		{WholeCell(2000), len("2000")},
		{GeneralCell(12.5), len("12.5")},
		{PercentCell(0.1667), len("17%")},
	} {
		if got := displayLength(c.cell.Value, c.cell.Kind); got != c.want {
			t.Errorf("displayLength(%v, kind %d) = %d, want %d", c.cell.Value, c.cell.Kind, got, c.want)
		}
	}
}

func TestDivide(t *testing.T) {
	if Divide(10, 4) != 2.5 || Divide(10, 0) != 0 {
		t.Fatal("Divide must divide, and give 0 for a zero divisor")
	}
}
