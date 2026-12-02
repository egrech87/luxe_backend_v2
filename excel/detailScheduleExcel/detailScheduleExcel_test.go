package detailScheduleExcel

import (
	"Quote/db/entity/entities/apertureEntity"
	"Quote/db/entity/entities/clientEntity"
	"Quote/db/entity/entities/colorEntity"
	"Quote/db/entity/entities/glassEntity"
	"Quote/db/entity/entities/profileEntity"
	"Quote/db/entity/entities/quoteEntity"
	"bytes"
	"math"
	"strconv"
	"testing"

	"github.com/xuri/excelize/v2"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func testAperture(id uint64, quantity int) *apertureEntity.ApertureEntity {
	a := apertureEntity.New()
	a.ID, a.Quantity = id, quantity
	a.UnitName, a.UnitNumber, a.Facade, a.Comment = "Window", 3, "Kitchen", "Check the frame"
	a.Width, a.Height, a.Area = 1000, 1500, 1.5
	a.MatrixCost, a.GlassCost, a.ColorCost, a.NetsCost, a.OtherCost = 240, 100, 40, 20, 0
	a.SupplierCost, a.ShippingCost, a.InstallationCost, a.ContingencyCost = 400, 30, 45, 20
	a.ItemCost, a.DiscountedSellingPrice = 495, 594
	a.TotalArea = 1.5 * float64(quantity)
	a.TotalDiscountedSellingPrice = 594 * float64(quantity)
	a.TotalCost = 495 * float64(quantity)
	a.TotalProfit = 99 * float64(quantity)
	a.Profile = &profileEntity.ProfileEntity{FriendlyName: "Slim Sliding Door"}
	a.Glass = &glassEntity.GlassEntity{FriendlyName: "4-12-4 Low-E"}
	a.Color = &colorEntity.ColorEntity{FriendlyName: "Anthracite"}
	return a
}

func TestNewRow(t *testing.T) {
	row := NewRow(testAperture(7, 2))

	if row.SKU != 7 || row.Unit != "Window 3" || row.Room != "Kitchen" || row.ApertureType != "Slim Sliding Door" ||
		row.Glass != "4-12-4 Low-E" || row.Colour != "Anthracite" || row.Qty != 2 || row.Comment != "Check the frame" {
		t.Fatalf("unexpected description: %+v", row)
	}

	// Per item
	if !near(row.TotalCost, 495) || !near(row.DiscSellingPrice, 594) || !near(row.Profit, 99) {
		t.Fatalf("unexpected per item figures: %+v", row)
	}
	// Line totals: the cost parts are the per item cost times the quantity
	if !near(row.TotalSupplierCost, 800) || !near(row.TotalShippingCost, 60) || !near(row.TotalInstallationCost, 90) || !near(row.TotalContingencyCost, 40) {
		t.Fatalf("unexpected line totals: %+v", row)
	}
	if !near(row.TotalSqm, 3) || !near(row.TotalDiscSellingPrice, 1188) || !near(row.TotalProfit, 198) || !near(row.LineTotalCost, 990) {
		t.Fatalf("unexpected line totals: %+v", row)
	}
	// Averages: per square metre of the line's total area
	if !near(row.DiscSellingPricePerSqm, 396) || !near(row.SupplierCostPerSqm, 800.0/3) || !near(row.TotalCostPerSqm, 330) || !near(row.TotalProfitPerSqm, 66) {
		t.Fatalf("unexpected averages: %+v", row)
	}

	// An aperture without area has no per square metre figures (and no division by zero)
	empty := apertureEntity.New()
	row = NewRow(empty)
	if row.DiscSellingPricePerSqm != 0 || row.TotalProfitPerSqm != 0 || row.Glass != "" || row.ApertureType != "" || row.Colour != "" {
		t.Fatalf("unexpected row for a bare aperture: %+v", row)
	}
}

func TestNewSummary(t *testing.T) {
	quote := quoteEntity.New()
	quote.Number, quote.FriendlyName = 1042, "Borg Residence"
	quote.ContingencyPerc, quote.ShippingPerUnit, quote.InstallationPerUnit, quote.DiscountPerc, quote.ProfitMargin = 5, 20, 35, 10, 25
	quote.Client = clientEntity.New()
	quote.Client.Name, quote.Client.Surname = "Maria", "Borg"

	// The calculations hold whole numbers as int, numbers as float64 or string, and NULL as nil
	summary := NewSummary(quote, map[string]any{
		"total_area": 7.89, "total_apertures": 4, "supplier_cost": "2070.00", "shipping_cost": float64(140),
		"installation_cost": 210.0, "contingency_cost": 105.0, "total_cost": 2525.0,
		"discount": 336.5, "sub_total": 3030.0, "gross_profit": 505.0,
	})
	if summary.Client != "Maria Borg" || summary.Number != 1042 || summary.FriendlyName != "Borg Residence" || summary.TotalApertures != 4 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if !near(summary.SupplierCost, 2070) || !near(summary.TotalCost, 2525) || !near(summary.DiscSellingPrice, 3030) || !near(summary.Profit, 505) {
		t.Fatalf("unexpected summary figures: %+v", summary)
	}
	// The selling price before the discount is the sub total plus the discount
	if !near(summary.SellingPrice, 3030+336.5) {
		t.Fatalf("unexpected selling price: %v", summary.SellingPrice)
	}

	// A quote without apertures has NULL totals
	summary = NewSummary(quote, map[string]any{"total_area": nil, "sub_total": nil})
	if summary.Sqm != 0 || summary.DiscSellingPrice != 0 || summary.SellingPrice != 0 {
		t.Fatalf("NULL totals must be 0: %+v", summary)
	}
}

func TestGroupThousandsAndDisplayLength(t *testing.T) {
	for number, want := range map[string]string{"0": "0", "999": "999", "1000": "1,000", "1234567.5": "1,234,567.5", "-1234.25": "-1,234.25", "12.5": "12.5"} {
		if got := groupThousands(number); got != want {
			t.Errorf("groupThousands(%q) = %q, want %q", number, got, want)
		}
	}

	styles := numberStyles{twoDp: 2, money: 4, thousands: 3}
	for _, c := range []struct {
		value any
		style int
		want  int
	}{
		{"Master Bedroom", 0, 14},
		{"Ünïcode", 0, 7}, // characters, not bytes
		{1234567.891, 4, len("1,234,567.89")},
		{12.5, 2, len("12.50")},
		{2000, 3, len("2,000")},
		{2000, 1, len("2000")},
		{12.5, 0, len("12.5")},
	} {
		if got := displayLength(c.value, c.style, styles); got != c.want {
			t.Errorf("displayLength(%v, style %d) = %d, want %d", c.value, c.style, got, c.want)
		}
	}
}

func TestGenerate(t *testing.T) {
	summary := Summary{
		Client: "Maria Borg", FriendlyName: "Borg Residence With A Very Long Friendly Name", Number: 1042,
		ContingencyPerc: 5, ShippingPerSqm: 20, InstallationPerSqm: 35, DiscountPerc: 10, ProfitPerc: 25,
		Sqm: 12.5, TotalApertures: 4, SupplierCost: 2070, ShippingCost: 140, InstallationCost: 210, ContingencyCost: 105,
		TotalCost: 2525, SellingPrice: 3366.67, Discount: 336.67, DiscSellingPrice: 3030, Profit: 505,
	}
	long := testAperture(2, 1)
	long.Comment = "A comment that is much longer than the narrow column of the template"
	long.Area, long.TotalArea = 123.45, 123.45 // would not fit the template's 5 wide SQM column

	out, err := Generate(summary, []*apertureEntity.ApertureEntity{testAperture(1, 2), long})
	if err != nil {
		t.Fatal(err)
	}
	file, err := excelize.OpenReader(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("the generated file cannot be opened: %v", err)
	}
	defer file.Close()

	sheet := file.GetSheetName(0)
	if sheet != "LUXE QUOTE DETAIL SCHEDULE" {
		t.Fatalf("unexpected sheet name %q", sheet)
	}
	text := func(cell string) string {
		value, err := file.GetCellValue(sheet, cell, excelize.Options{RawCellValue: true})
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	number := func(cell string) float64 {
		value, err := strconv.ParseFloat(text(cell), 64)
		if err != nil {
			t.Fatalf("%s is not a number: %q", cell, text(cell))
		}
		return value
	}

	// The template's headings and merged cells are kept
	for cell, want := range map[string]string{
		"A1": "1)", "B1": "Quote Summary", "A3": "Client", "T3": "Overall Gross Profit %", "W3": "Profit per SQM",
		"A7": "2)", "B7": "Quote Detailed Schedule", "L7": "PER ITEM", "X7": "LINE TOTAL", "AF7": "AVERAGES",
		"A8": "SKU Number", "J8": "Comment", "AI8": "Total Profit per SQM",
	} {
		if got := text(cell); got != want {
			t.Errorf("%s = %q, want %q", cell, got, want)
		}
	}
	merged, err := file.GetMergeCells(sheet)
	if err != nil {
		t.Fatal(err)
	}
	mergedRanges := map[string]bool{}
	for _, m := range merged {
		mergedRanges[m.GetStartAxis()+":"+m.GetEndAxis()] = true
	}
	for _, want := range []string{"L7:W7", "X7:AE7", "AF7:AI7"} {
		if !mergedRanges[want] {
			t.Errorf("the merged range %s is missing: %v", want, mergedRanges)
		}
	}

	// Section 1: one row of values
	if text("A4") != "Maria Borg" || number("C4") != 1042 || number("I4") != 12.5 || number("J4") != 4 || number("R4") != 3030 || number("S4") != 505 {
		t.Errorf("unexpected summary row: A4=%q C4=%q I4=%q J4=%q R4=%q S4=%q", text("A4"), text("C4"), text("I4"), text("J4"), text("R4"), text("S4"))
	}
	if !near(number("T4"), 505.0/3030.0) { // the template formats this cell as a percentage
		t.Errorf("unexpected overall gross profit ratio %v", number("T4"))
	}
	if !near(number("U4"), 2525/12.5) || !near(number("V4"), 3030/12.5) || !near(number("W4"), 505/12.5) {
		t.Errorf("unexpected per SQM figures: %v %v %v", number("U4"), number("V4"), number("W4"))
	}

	// Section 2: one row per aperture, starting in row 9, and nothing after them
	if number("A9") != 1 || text("B9") != "Window 3" || text("C9") != "Kitchen" || text("D9") != "Slim Sliding Door" || number("K9") != 2 {
		t.Errorf("unexpected first row: %q %q %q %q %q", text("A9"), text("B9"), text("C9"), text("D9"), text("K9"))
	}
	if number("U9") != 495 || number("V9") != 594 || number("W9") != 99 || number("Y9") != 1188 || number("AB9") != 800 || number("AF9") != 396 {
		t.Errorf("unexpected first row figures: U9=%q V9=%q W9=%q Y9=%q AB9=%q AF9=%q", text("U9"), text("V9"), text("W9"), text("Y9"), text("AB9"), text("AF9"))
	}
	if number("A10") != 2 || number("I10") != 123.45 {
		t.Errorf("unexpected second row: A10=%q I10=%q", text("A10"), text("I10"))
	}
	if text("A11") != "" {
		t.Errorf("row 11 must be empty, found %q", text("A11"))
	}

	// Text and numbers must not be cut off or show as ####: the columns are widened when needed, never narrowed
	templateWidths := map[string]float64{"B": 9, "I": 5.3, "J": 10, "C": 24.3}
	for column, templateWidth := range templateWidths {
		width, err := file.GetColWidth(sheet, column)
		if err != nil {
			t.Fatal(err)
		}
		if width < templateWidth-0.5 {
			t.Errorf("column %s is narrower (%v) than the template's (%v)", column, width, templateWidth)
		}
	}
	for column, minimum := range map[string]float64{"B": float64(len(summary.FriendlyName)), "I": float64(len("123.45")), "J": float64(len(long.Comment))} {
		width, _ := file.GetColWidth(sheet, column)
		if width < minimum && width < maxColumnWidth {
			t.Errorf("column %s (%v wide) is too narrow for its content (%v characters)", column, width, minimum)
		}
	}
}

func TestGenerateWithoutApertures(t *testing.T) {
	out, err := Generate(Summary{Client: "Maria Borg", Number: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	file, err := excelize.OpenReader(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	sheet := file.GetSheetName(0)
	if value, _ := file.GetCellValue(sheet, "A4"); value != "Maria Borg" {
		t.Errorf("A4 = %q", value)
	}
	if value, _ := file.GetCellValue(sheet, "A9"); value != "" {
		t.Errorf("A9 must be empty, found %q", value)
	}
	if value, _ := file.GetCellValue(sheet, "A8"); value != "SKU Number" {
		t.Errorf("the headings must be there: A8 = %q", value)
	}
}
