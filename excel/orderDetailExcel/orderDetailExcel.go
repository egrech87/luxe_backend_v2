// Package orderDetailExcel generates the "Order Detail Report" Excel file of a quote.
//
// The report is grouped by part order: the apertures of a quote that share an order reference (for example PO-1001) belong to
// the same part order. The file is based on template/Order_Detail_Report.xlsx, which has the headings, fills, column widths
// and merged cells. Section 1 (Order Summary) gets one row per part order, and section 2 (Order Detailed Schedule) one row
// per main aperture, ordered by part order.
//
// It compares what was quoted (the aperture's width and height) with what was ordered (its actual width and height).
package orderDetailExcel

import (
	"Quote/db/entity/entities/apertureEntity"
	"Quote/excel/excelUtils"
	_ "embed"
	"sort"
	"strings"
	"unicode"
)

//go:embed template/Order_Detail_Report.xlsx
var template []byte

const (
	firstSummaryRow = 4 // The first row of section 1 that receives values
	// The template leaves rows 4 to 6 for section 1 before the title of section 2 (row 7). One row is kept free as a
	// spacer, so from the third part order on, rows are inserted to push section 2 down.
	roomForSummaryRows = 2
	sectionTwoTitleRow = 7
	firstDetailRow     = 9 // The first row of section 2 that receives values, before any rows were inserted

	// NoPartOrder is how the Order Summary names the apertures that have no order reference
	NoPartOrder = "(none)"
)

// Quote holds the quote details shown in every row of section 1.
type Quote struct {
	Client       string
	FriendlyName string
	Number       int
}

// Row holds the values of one aperture in section 2 (Order Detailed Schedule), in the order of the columns.
type Row struct {
	// The aperture
	SKU          uint64
	Unit         string
	PartOrder    string
	ApertureType string
	Glass        string
	Colour       string
	Handle       string
	Comment      string
	Qty          int

	// What was quoted and what was ordered (actual)
	QuotedWidth  int
	QuotedHeight int
	QuotedSqm    float64
	ActualWidth  int
	ActualHeight int
	ActualSqm    float64

	// Per item
	SupplierCost     float64
	ShippingCost     float64
	InstallationCost float64
	ContingencyCost  float64
	TotalCost        float64
	DiscSellingPrice float64
	Profit           float64

	// Line total
	QuotedTotalSqm        float64
	OrderedTotalSqm       float64
	TotalDiscSellingPrice float64
	TotalProfit           float64
	LineTotalCost         float64
	TotalSupplierCost     float64
	TotalShippingCost     float64
	TotalInstallationCost float64
	TotalContingencyCost  float64

	// Averages (quoted): per square metre of the line's quoted total area
	DiscSellingPricePerSqm float64
	SupplierCostPerSqm     float64
	TotalCostPerSqm        float64
	TotalProfitPerSqm      float64

	// Quoted vs actual variance
	TotalSqmDifference float64 // The ordered total area minus the quoted total area
	TotalPriceVariance float64 // The area difference, priced at the quoted discounted selling price per square metre
}

// NewRow builds the values of an aperture. The aperture's calculated fields (costs, prices, quoted area) are used as they are,
// so any custom value entered for them is respected.
func NewRow(aperture *apertureEntity.ApertureEntity) Row {
	quantity := float64(aperture.GetQuantity())

	row := Row{
		SKU:       aperture.GetID(),
		Unit:      aperture.GetUnitFullName(),
		PartOrder: strings.TrimSpace(aperture.GetOrderReference()),
		Comment:   aperture.GetComment(),
		Qty:       aperture.GetQuantity(),

		QuotedWidth:  aperture.GetWidth(),
		QuotedHeight: aperture.GetHeight(),
		QuotedSqm:    aperture.GetArea(),
		ActualWidth:  aperture.GetActualWidth(),
		ActualHeight: aperture.GetActualHeight(),

		SupplierCost:     aperture.GetSupplierCost(),
		ShippingCost:     aperture.GetShippingCost(),
		InstallationCost: aperture.GetInstallationCost(),
		ContingencyCost:  aperture.GetContingencyCost(),
		TotalCost:        aperture.GetItemCost(),
		DiscSellingPrice: aperture.GetDiscountedSellingPrice(),

		QuotedTotalSqm:        aperture.GetTotalArea(),
		TotalDiscSellingPrice: aperture.GetTotalDiscountedSellingPrice(),
		TotalProfit:           aperture.GetTotalProfit(),
		LineTotalCost:         aperture.GetTotalCost(),
	}
	if aperture.Profile != nil {
		row.ApertureType = aperture.Profile.FriendlyName
	}
	if aperture.Glass != nil {
		row.Glass = aperture.Glass.FriendlyName
	}
	if aperture.Color != nil {
		row.Colour = aperture.Color.FriendlyName
	}
	if handle := aperture.GetHandleName(); handle != nil {
		row.Handle = handle.String()
	}

	row.ActualSqm = float64(row.ActualWidth) * float64(row.ActualHeight) / 1000000.0
	row.OrderedTotalSqm = row.ActualSqm * quantity

	row.Profit = row.DiscSellingPrice - row.TotalCost
	row.TotalSupplierCost = row.SupplierCost * quantity
	row.TotalShippingCost = row.ShippingCost * quantity
	row.TotalInstallationCost = row.InstallationCost * quantity
	row.TotalContingencyCost = row.ContingencyCost * quantity

	row.DiscSellingPricePerSqm = excelUtils.Divide(row.TotalDiscSellingPrice, row.QuotedTotalSqm)
	row.SupplierCostPerSqm = excelUtils.Divide(row.TotalSupplierCost, row.QuotedTotalSqm)
	row.TotalCostPerSqm = excelUtils.Divide(row.LineTotalCost, row.QuotedTotalSqm)
	row.TotalProfitPerSqm = excelUtils.Divide(row.TotalProfit, row.QuotedTotalSqm)

	row.TotalSqmDifference = row.OrderedTotalSqm - row.QuotedTotalSqm
	row.TotalPriceVariance = row.TotalSqmDifference * row.DiscSellingPricePerSqm

	return row
}

// PartOrderSummary holds the values of one row of section 1 (Order Summary): the totals of one part order.
type PartOrderSummary struct {
	PartOrder string // The order reference, or NoPartOrder

	QuotedSqm        float64
	OrderedSqm       float64
	SqmDifference    float64
	TotalApertures   int // The sum of the quantities
	SupplierCost     float64
	ShippingCost     float64
	InstallationCost float64
	ContingencyCost  float64
	TotalCost        float64
	DiscSellingPrice float64
	Profit           float64
	PriceVariance    float64

	// Derived
	GrossProfitRatio       float64 // Profit divided by the discounted selling price
	CostPerSqm             float64 // Per quoted square metre
	DiscSellingPricePerSqm float64
	ProfitPerSqm           float64
}

// Summarise totals the rows of each part order. The part orders come in natural order (PO-2 before PO-10), and the
// apertures without a part order come last.
func Summarise(rows []Row) []PartOrderSummary {
	byPartOrder := map[string]*PartOrderSummary{}
	for _, row := range rows {
		partOrder := row.PartOrder
		if partOrder == "" {
			partOrder = NoPartOrder
		}

		summary, found := byPartOrder[partOrder]
		if !found {
			summary = &PartOrderSummary{PartOrder: partOrder}
			byPartOrder[partOrder] = summary
		}

		summary.QuotedSqm += row.QuotedTotalSqm
		summary.OrderedSqm += row.OrderedTotalSqm
		summary.TotalApertures += row.Qty
		summary.SupplierCost += row.TotalSupplierCost
		summary.ShippingCost += row.TotalShippingCost
		summary.InstallationCost += row.TotalInstallationCost
		summary.ContingencyCost += row.TotalContingencyCost
		summary.TotalCost += row.LineTotalCost
		summary.DiscSellingPrice += row.TotalDiscSellingPrice
		summary.Profit += row.TotalProfit
		summary.PriceVariance += row.TotalPriceVariance
	}

	summaries := make([]PartOrderSummary, 0, len(byPartOrder))
	for _, summary := range byPartOrder {
		summary.SqmDifference = summary.OrderedSqm - summary.QuotedSqm
		summary.GrossProfitRatio = excelUtils.Divide(summary.Profit, summary.DiscSellingPrice)
		summary.CostPerSqm = excelUtils.Divide(summary.TotalCost, summary.QuotedSqm)
		summary.DiscSellingPricePerSqm = excelUtils.Divide(summary.DiscSellingPrice, summary.QuotedSqm)
		summary.ProfitPerSqm = excelUtils.Divide(summary.Profit, summary.QuotedSqm)

		summaries = append(summaries, *summary)
	}

	sort.Slice(summaries, func(i, j int) bool {
		return partOrderLess(summaries[i].PartOrder, summaries[j].PartOrder)
	})

	return summaries
}

// partOrderLess orders part orders naturally, with the apertures without a part order last.
func partOrderLess(a, b string) bool {
	if (a == NoPartOrder || a == "") != (b == NoPartOrder || b == "") {
		return b == NoPartOrder || b == "" // the one without a part order goes last
	}

	return naturalLess(a, b)
}

// naturalLess compares two texts so that the numbers in them are compared as numbers: "PO-2" is before "PO-10".
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		if unicode.IsDigit(rune(a[0])) && unicode.IsDigit(rune(b[0])) {
			numberA, restA := leadingDigits(a)
			numberB, restB := leadingDigits(b)
			numberA, numberB = strings.TrimLeft(numberA, "0"), strings.TrimLeft(numberB, "0")
			if len(numberA) != len(numberB) {
				return len(numberA) < len(numberB)
			}
			if numberA != numberB {
				return numberA < numberB
			}
			a, b = restA, restB
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}

	return len(a) < len(b)
}

func leadingDigits(text string) (digits, rest string) {
	end := 0
	for end < len(text) && unicode.IsDigit(rune(text[end])) {
		end++
	}
	return text[:end], text[end:]
}

// FilterByPartOrder returns the apertures whose order reference is one of the given ones, in their original order.
// The order references are compared without the spaces around them. Without any order reference nothing is filtered:
// all the apertures are returned.
func FilterByPartOrder(apertureList []*apertureEntity.ApertureEntity, orderReferences []string) []*apertureEntity.ApertureEntity {
	if len(orderReferences) == 0 {
		return apertureList
	}

	wanted := map[string]bool{}
	for _, orderReference := range orderReferences {
		wanted[strings.TrimSpace(orderReference)] = true
	}

	filtered := []*apertureEntity.ApertureEntity{}
	for _, aperture := range apertureList {
		if wanted[strings.TrimSpace(aperture.GetOrderReference())] {
			filtered = append(filtered, aperture)
		}
	}

	return filtered
}

// Generate fills the template for the given quote and (main) apertures and returns the Excel file.
func Generate(quote Quote, apertureList []*apertureEntity.ApertureEntity) ([]byte, error) {
	rows := make([]Row, 0, len(apertureList))
	for _, aperture := range apertureList {
		rows = append(rows, NewRow(aperture))
	}
	// The detailed schedule is by part order; within a part order the apertures stay in the order they were given
	sort.SliceStable(rows, func(i, j int) bool {
		return partOrderLess(rows[i].PartOrder, rows[j].PartOrder)
	})
	summaries := Summarise(rows)

	sheet, err := excelUtils.Open(template)
	if err != nil {
		return nil, err
	}
	defer sheet.Close()

	// Section 1 has a row per part order, so section 2 moves down when there are more than the template has room for
	inserted := 0
	if len(summaries) > roomForSummaryRows {
		inserted = len(summaries) - roomForSummaryRows
		if err := sheet.InsertRows(sectionTwoTitleRow, inserted); err != nil {
			return nil, err
		}
	}

	// Section 1: Order Summary (by Part Order)
	for i, summary := range summaries {
		cells := []excelUtils.Cell{
			excelUtils.TextCell(quote.Client),
			excelUtils.TextCell(quote.FriendlyName),
			excelUtils.WholeCell(quote.Number),
			excelUtils.TextCell(summary.PartOrder),
			excelUtils.TwoDpCell(summary.QuotedSqm),
			excelUtils.TwoDpCell(summary.OrderedSqm),
			excelUtils.TwoDpCell(summary.SqmDifference),
			excelUtils.WholeCell(summary.TotalApertures),
			excelUtils.MoneyCell(summary.SupplierCost),
			excelUtils.MoneyCell(summary.ShippingCost),
			excelUtils.MoneyCell(summary.InstallationCost),
			excelUtils.MoneyCell(summary.ContingencyCost),
			excelUtils.MoneyCell(summary.TotalCost),
			excelUtils.MoneyCell(summary.DiscSellingPrice),
			excelUtils.MoneyCell(summary.Profit),
			excelUtils.PercentCell(summary.GrossProfitRatio),
			excelUtils.MoneyCell(summary.CostPerSqm),
			excelUtils.MoneyCell(summary.DiscSellingPricePerSqm),
			excelUtils.MoneyCell(summary.ProfitPerSqm),
			excelUtils.MoneyCell(summary.PriceVariance),
		}
		if err := sheet.WriteRow(firstSummaryRow+i, cells); err != nil {
			return nil, err
		}
	}

	// Section 2: Order Detailed Schedule (by Part Order)
	for i, row := range rows {
		cells := []excelUtils.Cell{
			excelUtils.WholeCell(int(row.SKU)),
			excelUtils.TextCell(row.Unit),
			excelUtils.TextCell(row.PartOrder),
			excelUtils.TextCell(row.ApertureType),
			excelUtils.TextCell(row.Glass),
			excelUtils.TextCell(row.Colour),
			excelUtils.TextCell(row.Handle),
			excelUtils.ThousandsCell(row.QuotedWidth),
			excelUtils.ThousandsCell(row.QuotedHeight),
			excelUtils.TwoDpCell(row.QuotedSqm),
			excelUtils.ThousandsCell(row.ActualWidth),
			excelUtils.ThousandsCell(row.ActualHeight),
			excelUtils.TwoDpCell(row.ActualSqm),
			excelUtils.TextCell(row.Comment),
			excelUtils.WholeCell(row.Qty),

			excelUtils.MoneyCell(row.SupplierCost),
			excelUtils.MoneyCell(row.ShippingCost),
			excelUtils.MoneyCell(row.InstallationCost),
			excelUtils.MoneyCell(row.ContingencyCost),
			excelUtils.MoneyCell(row.TotalCost),
			excelUtils.MoneyCell(row.DiscSellingPrice),
			excelUtils.MoneyCell(row.Profit),

			excelUtils.TwoDpCell(row.QuotedTotalSqm),
			excelUtils.TwoDpCell(row.OrderedTotalSqm),
			excelUtils.MoneyCell(row.TotalDiscSellingPrice),
			excelUtils.MoneyCell(row.TotalProfit),
			excelUtils.MoneyCell(row.LineTotalCost),
			excelUtils.MoneyCell(row.TotalSupplierCost),
			excelUtils.MoneyCell(row.TotalShippingCost),
			excelUtils.MoneyCell(row.TotalInstallationCost),
			excelUtils.MoneyCell(row.TotalContingencyCost),

			excelUtils.MoneyCell(row.DiscSellingPricePerSqm),
			excelUtils.MoneyCell(row.SupplierCostPerSqm),
			excelUtils.MoneyCell(row.TotalCostPerSqm),
			excelUtils.MoneyCell(row.TotalProfitPerSqm),

			excelUtils.TwoDpCell(row.TotalSqmDifference),
			excelUtils.MoneyCell(row.TotalPriceVariance),
		}
		if err := sheet.WriteRow(firstDetailRow+inserted+i, cells); err != nil {
			return nil, err
		}
	}

	return sheet.Bytes()
}
