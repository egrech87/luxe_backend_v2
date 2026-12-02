// Package detailScheduleExcel generates the "Quote Detail Schedule" Excel file of a quote.
//
// The file is based on template/Quote_Detail_Schedule.xlsx, which has the headings, fills, column widths and merged cells.
// Section 1 (Quote Summary) gets one row of values in row 4, and section 2 (Quote Detailed Schedule) one row per main aperture,
// starting in row 9.
package detailScheduleExcel

import (
	"Quote/db/entity/entities/apertureEntity"
	"Quote/db/entity/entities/quoteEntity"
	"Quote/excel/excelUtils"
	"Quote/utils/anyUtils"
	_ "embed"
)

//go:embed template/Quote_Detail_Schedule.xlsx
var template []byte

const (
	summaryRow     = 4 // The row of section 1 that receives the values
	firstDetailRow = 9 // The first row of section 2 that receives the values
)

// Summary holds the values of section 1 (Quote Summary).
type Summary struct {
	Client             string
	FriendlyName       string
	Number             int
	ContingencyPerc    float64
	ShippingPerSqm     float64
	InstallationPerSqm float64
	DiscountPerc       float64
	ProfitPerc         float64
	Sqm                float64
	TotalApertures     int
	SupplierCost       float64
	ShippingCost       float64
	InstallationCost   float64
	ContingencyCost    float64
	TotalCost          float64
	SellingPrice       float64 // Before the discount
	Discount           float64
	DiscSellingPrice   float64 // After the discount
	Profit             float64
}

// NewSummary builds the Quote Summary values from a quote and its calculations (see quoteDao.ReadCalculationsByID).
func NewSummary(quote *quoteEntity.QuoteEntity, calculations map[string]any) Summary {
	number := func(key string) float64 {
		// The calculations hold whole numbers as int and the other numbers as float64, strings or NULL (nil)
		switch value := calculations[key].(type) {
		case int:
			return float64(value)
		case int32:
			return float64(value)
		}

		value, err := anyUtils.ToFloat64(calculations[key])
		if err != nil {
			return 0 // A quote without apertures has no totals (NULL)
		}
		return value
	}

	summary := Summary{
		FriendlyName:       quote.FriendlyName,
		Number:             quote.Number,
		ContingencyPerc:    quote.ContingencyPerc,
		ShippingPerSqm:     quote.ShippingPerUnit,
		InstallationPerSqm: quote.InstallationPerUnit,
		DiscountPerc:       quote.DiscountPerc,
		ProfitPerc:         quote.ProfitMargin,
		Sqm:                number("total_area"),
		TotalApertures:     int(number("total_apertures")),
		SupplierCost:       number("supplier_cost"),
		ShippingCost:       number("shipping_cost"),
		InstallationCost:   number("installation_cost"),
		ContingencyCost:    number("contingency_cost"),
		TotalCost:          number("total_cost"),
		Discount:           number("discount"),
		DiscSellingPrice:   number("sub_total"),
		Profit:             number("gross_profit"),
	}
	if quote.Client != nil {
		summary.Client = quote.Client.GetFullName()
	}
	// The sub total is the total of the discounted selling prices, so the selling price before the discount is the sub total plus the discount
	summary.SellingPrice = summary.DiscSellingPrice + summary.Discount

	return summary
}

// Row holds the values of one aperture in section 2 (Quote Detailed Schedule), in the order of the columns.
type Row struct {
	// The aperture
	SKU          uint64
	Unit         string
	Room         string
	ApertureType string
	Glass        string
	Colour       string
	Width        int
	Height       int
	Sqm          float64
	Comment      string
	Qty          int

	// Per item
	MatrixCost       float64
	GlassCost        float64
	ColorCost        float64
	NetsCost         float64
	OtherCost        float64
	SupplierCost     float64
	ShippingCost     float64
	InstallationCost float64
	ContingencyCost  float64
	TotalCost        float64
	DiscSellingPrice float64
	Profit           float64

	// Line total
	TotalSqm              float64
	TotalDiscSellingPrice float64
	TotalProfit           float64
	LineTotalCost         float64
	TotalSupplierCost     float64
	TotalShippingCost     float64
	TotalInstallationCost float64
	TotalContingencyCost  float64

	// Averages (per square metre of the line's total area)
	DiscSellingPricePerSqm float64
	SupplierCostPerSqm     float64
	TotalCostPerSqm        float64
	TotalProfitPerSqm      float64
}

// NewRow builds the values of an aperture. The aperture's calculated fields (costs, prices, areas) are used as they are,
// so any custom value entered for them is respected.
func NewRow(aperture *apertureEntity.ApertureEntity) Row {
	quantity := float64(aperture.GetQuantity())

	row := Row{
		SKU:     aperture.GetID(),
		Unit:    aperture.GetUnitFullName(),
		Room:    aperture.GetFacade(),
		Width:   aperture.GetWidth(),
		Height:  aperture.GetHeight(),
		Sqm:     aperture.GetArea(),
		Comment: aperture.GetComment(),
		Qty:     aperture.GetQuantity(),

		MatrixCost:       aperture.GetMatrixCost(),
		GlassCost:        aperture.GetGlassCost(),
		ColorCost:        aperture.GetColorCost(),
		NetsCost:         aperture.GetNetsCost(),
		OtherCost:        aperture.GetOtherCost(),
		SupplierCost:     aperture.GetSupplierCost(),
		ShippingCost:     aperture.GetShippingCost(),
		InstallationCost: aperture.GetInstallationCost(),
		ContingencyCost:  aperture.GetContingencyCost(),
		TotalCost:        aperture.GetItemCost(),
		DiscSellingPrice: aperture.GetDiscountedSellingPrice(),

		TotalSqm:              aperture.GetTotalArea(),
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

	row.Profit = row.DiscSellingPrice - row.TotalCost
	row.TotalSupplierCost = row.SupplierCost * quantity
	row.TotalShippingCost = row.ShippingCost * quantity
	row.TotalInstallationCost = row.InstallationCost * quantity
	row.TotalContingencyCost = row.ContingencyCost * quantity

	row.DiscSellingPricePerSqm = excelUtils.Divide(row.TotalDiscSellingPrice, row.TotalSqm)
	row.SupplierCostPerSqm = excelUtils.Divide(row.TotalSupplierCost, row.TotalSqm)
	row.TotalCostPerSqm = excelUtils.Divide(row.LineTotalCost, row.TotalSqm)
	row.TotalProfitPerSqm = excelUtils.Divide(row.TotalProfit, row.TotalSqm)

	return row
}

// Generate fills the template with the given summary and apertures and returns the Excel file.
func Generate(summary Summary, apertureList []*apertureEntity.ApertureEntity) ([]byte, error) {
	sheet, err := excelUtils.Open(template)
	if err != nil {
		return nil, err
	}
	defer sheet.Close()

	// Section 1: Quote Summary
	{
		totalPerSqm := func(total float64) float64 { return excelUtils.Divide(total, summary.Sqm) }

		// "Overall Gross Profit %" is a ratio, shown as a percentage
		grossProfitRatio := excelUtils.Divide(summary.Profit, summary.DiscSellingPrice)

		cells := []excelUtils.Cell{
			excelUtils.TextCell(summary.Client),
			excelUtils.TextCell(summary.FriendlyName),
			excelUtils.WholeCell(summary.Number),
			excelUtils.GeneralCell(summary.ContingencyPerc),
			excelUtils.MoneyCell(summary.ShippingPerSqm),
			excelUtils.MoneyCell(summary.InstallationPerSqm),
			excelUtils.GeneralCell(summary.DiscountPerc),
			excelUtils.GeneralCell(summary.ProfitPerc),
			excelUtils.TwoDpCell(summary.Sqm),
			excelUtils.WholeCell(summary.TotalApertures),
			excelUtils.MoneyCell(summary.SupplierCost),
			excelUtils.MoneyCell(summary.ShippingCost),
			excelUtils.MoneyCell(summary.InstallationCost),
			excelUtils.MoneyCell(summary.ContingencyCost),
			excelUtils.MoneyCell(summary.TotalCost),
			excelUtils.MoneyCell(summary.SellingPrice),
			excelUtils.MoneyCell(summary.Discount),
			excelUtils.MoneyCell(summary.DiscSellingPrice),
			excelUtils.MoneyCell(summary.Profit),
			excelUtils.PercentCell(grossProfitRatio),
			excelUtils.MoneyCell(totalPerSqm(summary.TotalCost)),
			excelUtils.MoneyCell(totalPerSqm(summary.DiscSellingPrice)),
			excelUtils.MoneyCell(totalPerSqm(summary.Profit)),
		}
		if err := sheet.WriteRow(summaryRow, cells); err != nil {
			return nil, err
		}
	}

	// Section 2: Quote Detailed Schedule
	for i, aperture := range apertureList {
		row := NewRow(aperture)

		cells := []excelUtils.Cell{
			excelUtils.WholeCell(int(row.SKU)),
			excelUtils.TextCell(row.Unit),
			excelUtils.TextCell(row.Room),
			excelUtils.TextCell(row.ApertureType),
			excelUtils.TextCell(row.Glass),
			excelUtils.TextCell(row.Colour),
			excelUtils.ThousandsCell(row.Width),
			excelUtils.ThousandsCell(row.Height),
			excelUtils.TwoDpCell(row.Sqm),
			excelUtils.TextCell(row.Comment),
			excelUtils.WholeCell(row.Qty),

			excelUtils.MoneyCell(row.MatrixCost),
			excelUtils.MoneyCell(row.GlassCost),
			excelUtils.MoneyCell(row.ColorCost),
			excelUtils.MoneyCell(row.NetsCost),
			excelUtils.MoneyCell(row.OtherCost),
			excelUtils.MoneyCell(row.SupplierCost),
			excelUtils.MoneyCell(row.ShippingCost),
			excelUtils.MoneyCell(row.InstallationCost),
			excelUtils.MoneyCell(row.ContingencyCost),
			excelUtils.MoneyCell(row.TotalCost),
			excelUtils.MoneyCell(row.DiscSellingPrice),
			excelUtils.MoneyCell(row.Profit),

			excelUtils.TwoDpCell(row.TotalSqm),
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
		}
		if err := sheet.WriteRow(firstDetailRow+i, cells); err != nil {
			return nil, err
		}
	}

	return sheet.Bytes()
}
