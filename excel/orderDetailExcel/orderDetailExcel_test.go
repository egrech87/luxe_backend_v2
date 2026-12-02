package orderDetailExcel

import (
	"Quote/db/entity/entities/apertureEntity"
	"Quote/db/entity/entities/colorEntity"
	"Quote/db/entity/entities/glassEntity"
	"Quote/db/entity/entities/profileEntity"
	"Quote/db/entity/enums/handleTypes"
	"Quote/excel/excelUtils"
	"bytes"
	"math"
	"strconv"
	"testing"

	"github.com/xuri/excelize/v2"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// testAperture is quoted 1000 x 1500 (1.5 sqm each) and ordered 1100 x 1500 (1.65 sqm each)
func testAperture(id uint64, partOrder string, quantity int) *apertureEntity.ApertureEntity {
	a := apertureEntity.New()
	a.ID, a.Quantity, a.OrderReference = id, quantity, partOrder
	a.UnitName, a.UnitNumber, a.Comment = "Window", 3, "Check the frame"
	handle := int(handleType.Right)
	a.Handle = &handle
	a.Width, a.Height, a.Area = 1000, 1500, 1.5
	a.ActualWidth, a.ActualHeight = 1100, 1500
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
	row := NewRow(testAperture(7, " PO-1001 ", 2))

	if row.SKU != 7 || row.Unit != "Window 3" || row.PartOrder != "PO-1001" || row.ApertureType != "Slim Sliding Door" ||
		row.Glass != "4-12-4 Low-E" || row.Colour != "Anthracite" || row.Handle != "Right" || row.Qty != 2 {
		t.Fatalf("unexpected description: %+v", row)
	}

	// Quoted and actual sizes
	if row.QuotedWidth != 1000 || row.QuotedHeight != 1500 || !near(row.QuotedSqm, 1.5) ||
		row.ActualWidth != 1100 || row.ActualHeight != 1500 || !near(row.ActualSqm, 1.65) {
		t.Fatalf("unexpected sizes: %+v", row)
	}
	// Line totals
	if !near(row.QuotedTotalSqm, 3) || !near(row.OrderedTotalSqm, 3.3) || !near(row.TotalDiscSellingPrice, 1188) || !near(row.TotalProfit, 198) || !near(row.LineTotalCost, 990) {
		t.Fatalf("unexpected line totals: %+v", row)
	}
	if !near(row.TotalSupplierCost, 800) || !near(row.TotalShippingCost, 60) || !near(row.TotalInstallationCost, 90) || !near(row.TotalContingencyCost, 40) || !near(row.Profit, 99) {
		t.Fatalf("unexpected costs: %+v", row)
	}
	// Averages are per quoted square metre
	if !near(row.DiscSellingPricePerSqm, 396) || !near(row.TotalCostPerSqm, 330) || !near(row.TotalProfitPerSqm, 66) {
		t.Fatalf("unexpected averages: %+v", row)
	}
	// The ordered area is 0.3 sqm bigger than the quoted one, priced at the quoted 396 per sqm
	if !near(row.TotalSqmDifference, 0.3) || !near(row.TotalPriceVariance, 0.3*396) {
		t.Fatalf("unexpected variance: difference %v, price variance %v", row.TotalSqmDifference, row.TotalPriceVariance)
	}

	// An ordered area smaller than the quoted one gives a negative variance
	smaller := testAperture(8, "PO-1", 1)
	smaller.ActualWidth = 900
	if row := NewRow(smaller); !near(row.TotalSqmDifference, -0.15) || row.TotalPriceVariance >= 0 {
		t.Fatalf("expected a negative variance, got %v and %v", row.TotalSqmDifference, row.TotalPriceVariance)
	}

	// A bare aperture gives a row without division by zero
	if row := NewRow(apertureEntity.New()); row.TotalPriceVariance != 0 || row.Handle != "" || row.Glass != "" || row.PartOrder != "" {
		t.Fatalf("unexpected row for a bare aperture: %+v", row)
	}
}

func TestSummarise(t *testing.T) {
	rows := []Row{
		NewRow(testAperture(1, "PO-10", 2)),
		NewRow(testAperture(2, "PO-2", 1)),
		NewRow(testAperture(3, "", 1)), // no part order
		NewRow(testAperture(4, "PO-10", 1)),
	}
	summaries := Summarise(rows)

	// Natural order: PO-2 before PO-10, and the apertures without a part order last
	if len(summaries) != 3 || summaries[0].PartOrder != "PO-2" || summaries[1].PartOrder != "PO-10" || summaries[2].PartOrder != NoPartOrder {
		t.Fatalf("unexpected part orders: %+v", summaries)
	}

	po10 := summaries[1] // apertures 1 (qty 2) and 4 (qty 1)
	if po10.TotalApertures != 3 || !near(po10.QuotedSqm, 4.5) || !near(po10.OrderedSqm, 4.95) || !near(po10.SqmDifference, 0.45) {
		t.Fatalf("unexpected areas or count: %+v", po10)
	}
	if !near(po10.SupplierCost, 1200) || !near(po10.ShippingCost, 90) || !near(po10.InstallationCost, 135) || !near(po10.ContingencyCost, 60) || !near(po10.TotalCost, 1485) {
		t.Fatalf("unexpected costs: %+v", po10)
	}
	if !near(po10.DiscSellingPrice, 1782) || !near(po10.Profit, 297) || !near(po10.GrossProfitRatio, 297.0/1782.0) {
		t.Fatalf("unexpected prices: %+v", po10)
	}
	if !near(po10.CostPerSqm, 330) || !near(po10.DiscSellingPricePerSqm, 396) || !near(po10.ProfitPerSqm, 66) || !near(po10.PriceVariance, 0.45*396) {
		t.Fatalf("unexpected per sqm figures: %+v", po10)
	}

	if got := Summarise(nil); len(got) != 0 {
		t.Fatalf("no rows must give no part orders, got %+v", got)
	}
}

func TestNaturalLess(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"PO-2", "PO-10", true},
		{"PO-10", "PO-2", false},
		{"PO-1001", "PO-1002", true},
		{"po-1", "PO-1", false}, // case does not matter
		{"PO-01", "PO-1", false},
		{"A-1", "B-1", true},
		{"PO-1", "PO-1a", true},
		{"PO-1", "PO-1", false},
	} {
		if got := naturalLess(c.a, c.b); got != c.want {
			t.Errorf("naturalLess(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
	if !partOrderLess("PO-99", NoPartOrder) || partOrderLess(NoPartOrder, "PO-99") || !partOrderLess("PO-99", "") {
		t.Error("the apertures without a part order must come last")
	}
}

func openGenerated(t *testing.T, quote Quote, apertures []*apertureEntity.ApertureEntity) (*excelize.File, func(cell string) string) {
	t.Helper()
	out, err := Generate(quote, apertures)
	if err != nil {
		t.Fatal(err)
	}
	file, err := excelize.OpenReader(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("the generated file cannot be opened: %v", err)
	}
	t.Cleanup(func() { file.Close() })

	sheet := file.GetSheetName(0)
	return file, func(cell string) string {
		value, err := file.GetCellValue(sheet, cell, excelize.Options{RawCellValue: true})
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func asNumber(t *testing.T, text string, cell string) float64 {
	t.Helper()
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		t.Fatalf("%s is not a number: %q", cell, text)
	}
	return value
}

func TestGenerate(t *testing.T) {
	quote := Quote{Client: "Maria Borg", FriendlyName: "Borg Residence", Number: 1042}
	// Given out of order: the schedule is by part order (natural order), the apertures without one last
	file, text := openGenerated(t, quote, []*apertureEntity.ApertureEntity{
		testAperture(1, "PO-10", 2),
		testAperture(2, "PO-2", 1),
		testAperture(3, "", 1),
	})
	sheet := file.GetSheetName(0)
	if sheet != "Order Detail Report" {
		t.Fatalf("unexpected sheet name %q", sheet)
	}
	number := func(cell string) float64 { return asNumber(t, text(cell), cell) }

	// The template's headings are where they were: 3 part orders need 1 extra row, so section 2 moves down by 1
	for cell, want := range map[string]string{
		"A1": "1)", "B1": "Order Summary (by Part Order)", "A3": "Client", "D3": "Part Order No.", "T3": "Price Variance",
		"A8": "2)", "B8": "Order Detailed Schedule (by Part Order)", "P8": "PER ITEM", "W8": "LINE TOTAL", "AF8": "AVERAGES (QUOTED)", "AJ8": "Quoted vs Actual Variance",
		"A9": "SKU Number", "C9": "Part Order No.", "AJ9": "Total SQM Difference", "AK9": "Total Price Variance ",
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
	for _, want := range []string{"P8:V8", "W8:AE8", "AF8:AI8", "AJ8:AK8"} {
		if !mergedRanges[want] {
			t.Errorf("the merged range %s is missing: %v", want, mergedRanges)
		}
	}
	if height, _ := file.GetRowHeight(sheet, 9); height < 50 {
		t.Errorf("the heading row lost its height: %v", height)
	}

	// Section 1: a row per part order (PO-2, PO-10, then none), each with the quote's details
	for row, partOrder := range map[int]string{4: "PO-2", 5: "PO-10", 6: NoPartOrder} {
		if text("A"+strconv.Itoa(row)) != "Maria Borg" || text("B"+strconv.Itoa(row)) != "Borg Residence" || number("C"+strconv.Itoa(row)) != 1042 || text("D"+strconv.Itoa(row)) != partOrder {
			t.Errorf("unexpected summary row %d: %q %q %q %q", row, text("A"+strconv.Itoa(row)), text("B"+strconv.Itoa(row)), text("C"+strconv.Itoa(row)), text("D"+strconv.Itoa(row)))
		}
	}
	// PO-10 is the aperture with quantity 2: 3 sqm quoted, 3.3 sqm ordered
	if !near(number("E5"), 3) || !near(number("F5"), 3.3) || !near(number("G5"), 0.3) || number("H5") != 2 || !near(number("T5"), 0.3*396) {
		t.Errorf("unexpected PO-10 row: E5=%q F5=%q G5=%q H5=%q T5=%q", text("E5"), text("F5"), text("G5"), text("H5"), text("T5"))
	}
	if !near(number("P5"), 198.0/1188.0) {
		t.Errorf("unexpected overall gross profit ratio %v", number("P5"))
	}
	if text("A7") != "" {
		t.Errorf("row 7 must stay free as a spacer, found %q", text("A7"))
	}

	// Section 2: one row per aperture from row 10, by part order
	for row, sku := range map[int]float64{10: 2, 11: 1, 12: 3} {
		if number("A"+strconv.Itoa(row)) != sku {
			t.Errorf("row %d has SKU %v, want %v", row, text("A"+strconv.Itoa(row)), sku)
		}
	}
	if text("B11") != "Window 3" || text("C11") != "PO-10" || text("D11") != "Slim Sliding Door" || text("G11") != "Right" || text("C12") != "" {
		t.Errorf("unexpected row 11: %q %q %q %q C12=%q", text("B11"), text("C11"), text("D11"), text("G11"), text("C12"))
	}
	if number("H11") != 1000 || number("K11") != 1100 || !near(number("J11"), 1.5) || !near(number("M11"), 1.65) || number("O11") != 2 {
		t.Errorf("unexpected quoted and actual sizes in row 11: H=%q J=%q K=%q M=%q O=%q", text("H11"), text("J11"), text("K11"), text("M11"), text("O11"))
	}
	if !near(number("W11"), 3) || !near(number("X11"), 3.3) || !near(number("AJ11"), 0.3) || !near(number("AK11"), 0.3*396) || number("AF11") != 396 {
		t.Errorf("unexpected totals in row 11: W=%q X=%q AJ=%q AK=%q AF=%q", text("W11"), text("X11"), text("AJ11"), text("AK11"), text("AF11"))
	}
	if text("A13") != "" {
		t.Errorf("row 13 must be empty, found %q", text("A13"))
	}
}

func TestGenerateRoomInTemplate(t *testing.T) {
	// Up to two part orders fit where the template has room: section 2 stays where it was
	_, text := openGenerated(t, Quote{Number: 1}, []*apertureEntity.ApertureEntity{testAperture(1, "PO-1", 1), testAperture(2, "PO-2", 1)})
	if text("B7") != "Order Detailed Schedule (by Part Order)" || text("A8") != "SKU Number" || text("A9") != "1" || text("A10") != "2" {
		t.Errorf("section 2 moved or is wrong: B7=%q A8=%q A9=%q A10=%q", text("B7"), text("A8"), text("A9"), text("A10"))
	}
	if text("D4") != "PO-1" || text("D5") != "PO-2" || text("D6") != "" {
		t.Errorf("unexpected summary rows: %q %q %q", text("D4"), text("D5"), text("D6"))
	}
}

func TestGenerateManyPartOrders(t *testing.T) {
	var apertures []*apertureEntity.ApertureEntity
	for i := 1; i <= 8; i++ {
		apertures = append(apertures, testAperture(uint64(i), "PO-"+strconv.Itoa(i), 1))
	}
	// 8 part orders: 6 rows are inserted, so section 2 starts at row 7 + 6 and its data at row 9 + 6
	_, text := openGenerated(t, Quote{Number: 1}, apertures)
	if text("D4") != "PO-1" || text("D11") != "PO-8" || text("A11") != "Maria" && text("A11") != "" {
		t.Errorf("unexpected summary rows: D4=%q D11=%q", text("D4"), text("D11"))
	}
	if text("B13") != "Order Detailed Schedule (by Part Order)" || text("A14") != "SKU Number" || text("A15") != "1" || text("A22") != "8" || text("A23") != "" {
		t.Errorf("section 2 is not where it should be: B13=%q A14=%q A15=%q A22=%q A23=%q", text("B13"), text("A14"), text("A15"), text("A22"), text("A23"))
	}
}

func TestGenerateWithoutApertures(t *testing.T) {
	file, text := openGenerated(t, Quote{Client: "Maria Borg", Number: 1}, nil)
	_ = file
	if text("A3") != "Client" || text("A8") != "SKU Number" {
		t.Errorf("the headings must be there: A3=%q A8=%q", text("A3"), text("A8"))
	}
	if text("A4") != "" || text("A9") != "" {
		t.Errorf("there must be no values: A4=%q A9=%q", text("A4"), text("A9"))
	}
}

func TestColumnsAreFitted(t *testing.T) {
	long := testAperture(1, "PO-1", 1)
	long.Comment = "A comment that is much longer than the narrow column of the template"
	long.ActualWidth, long.ActualHeight = 12345, 12345 // 152.4 sqm would not fit the template's narrow column
	file, _ := openGenerated(t, Quote{Number: 1}, []*apertureEntity.ApertureEntity{long})
	sheet := file.GetSheetName(0)

	for column, want := range map[string]float64{"N": float64(len(long.Comment)), "M": float64(len("152.42"))} {
		width, err := file.GetColWidth(sheet, column)
		if err != nil {
			t.Fatal(err)
		}
		if width < want && width < excelUtils.MaxColumnWidth {
			t.Errorf("column %s (%v wide) is too narrow for its content (%v characters)", column, width, want)
		}
	}
}

func TestFilterByPartOrder(t *testing.T) {
	apertures := []*apertureEntity.ApertureEntity{
		testAperture(1, "PO-1001", 1),
		testAperture(2, "PO-1002", 1),
		testAperture(3, "", 1),
		testAperture(4, " PO-1001 ", 1), // the spaces around the order reference do not matter
		testAperture(5, "PO-1003", 1),
	}
	ids := func(list []*apertureEntity.ApertureEntity) []uint64 {
		result := []uint64{}
		for _, a := range list {
			result = append(result, a.GetID())
		}
		return result
	}
	equal := func(a, b []uint64) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	// No order reference: all the apertures
	if got := ids(FilterByPartOrder(apertures, nil)); !equal(got, []uint64{1, 2, 3, 4, 5}) {
		t.Errorf("no order reference: got %v", got)
	}
	// One order reference: only the apertures that have it, in their original order
	if got := ids(FilterByPartOrder(apertures, []string{"PO-1001"})); !equal(got, []uint64{1, 4}) {
		t.Errorf("one order reference: got %v", got)
	}
	// Several order references: the apertures that have any of them
	if got := ids(FilterByPartOrder(apertures, []string{"PO-1003", "PO-1001"})); !equal(got, []uint64{1, 4, 5}) {
		t.Errorf("two order references: got %v", got)
	}
	// An order reference that no aperture has
	if got := FilterByPartOrder(apertures, []string{"PO-9999"}); len(got) != 0 {
		t.Errorf("an unknown order reference must give no apertures, got %v", ids(got))
	}
	// The case matters, like everywhere else
	if got := FilterByPartOrder(apertures, []string{"po-1001"}); len(got) != 0 {
		t.Errorf("the order reference is case sensitive, got %v", ids(got))
	}

	// The report covers only the filtered apertures: a filtered Order Summary has just the requested part orders
	filtered := FilterByPartOrder(apertures, []string{"PO-1001", "PO-1002"})
	_, text := openGenerated(t, Quote{Number: 1}, filtered)
	if text("D4") != "PO-1001" || text("D5") != "PO-1002" || text("D6") != "" {
		t.Errorf("unexpected part orders in the summary: %q %q %q", text("D4"), text("D5"), text("D6"))
	}
	if asNumber(t, text("H4"), "H4") != 2 { // apertures 1 and 4, quantity 1 each
		t.Errorf("PO-1001 must have 2 apertures, got %q", text("H4"))
	}
}
