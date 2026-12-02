// Package detailScheduleExcel generates the "Quote Detail Schedule" Excel file of a quote.
//
// The file is based on template/Quote_Detail_Schedule.xlsx, which has the headings, fills, column widths and merged cells.
// Section 1 (Quote Summary) gets one row of values in row 4, and section 2 (Quote Detailed Schedule) one row per main aperture,
// starting in row 9.
package detailScheduleExcel

import (
	"Quote/db/entity/entities/apertureEntity"
	"Quote/db/entity/entities/quoteEntity"
	"Quote/utils/anyUtils"
	"bytes"
	_ "embed"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pkg/errors"
	"github.com/xuri/excelize/v2"
)

//go:embed template/Quote_Detail_Schedule.xlsx
var template []byte

const (
	summaryRow     = 4 // The row of section 1 that receives the values
	firstDetailRow = 9 // The first row of section 2 that receives the values

	maxColumnWidth = 45 // The widest a text column is made to fit its content
)

// Excel number formats (built-in format ids)
const (
	formatGeneral = 0  // General
	formatText    = 49 // @
	formatWhole   = 1  // 0
	formatTwoDp   = 2  // 0.00
	formatMoney   = 4  // #,##0.00
	formatThouss  = 3  // #,##0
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

// divide returns a / b, or 0 when b is 0 (an aperture without area has no per square metre figures).
func divide(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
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

	row.DiscSellingPricePerSqm = divide(row.TotalDiscSellingPrice, row.TotalSqm)
	row.SupplierCostPerSqm = divide(row.TotalSupplierCost, row.TotalSqm)
	row.TotalCostPerSqm = divide(row.LineTotalCost, row.TotalSqm)
	row.TotalProfitPerSqm = divide(row.TotalProfit, row.TotalSqm)

	return row
}

// Generate fills the template with the given summary and apertures and returns the Excel file.
func Generate(summary Summary, apertureList []*apertureEntity.ApertureEntity) ([]byte, error) {
	file, err := excelize.OpenReader(bytes.NewReader(template))
	if err != nil {
		return nil, errors.Wrap(err, "failed to open the Excel template")
	}
	defer file.Close()

	sheet := file.GetSheetName(file.GetActiveSheetIndex())

	// The template gives every column the heading style (bold and underlined) as its default, and the cells of the data rows
	// inherit it. Every value written gets an explicit plain style so that the data does not look like a heading.
	plainFont := &excelize.Font{Family: "Aptos Narrow", Size: 11}
	style := func(numberFormat int) int {
		id, styleErr := file.NewStyle(&excelize.Style{NumFmt: numberFormat, Font: plainFont})
		if styleErr != nil && err == nil {
			err = styleErr
		}
		return id
	}
	generalNumber, textFormat := style(formatGeneral), style(formatText)
	whole, twoDp, money, thousands := style(formatWhole), style(formatTwoDp), style(formatMoney), style(formatThouss)
	if err != nil {
		return nil, err
	}
	styles := numberStyles{twoDp: twoDp, money: money, thousands: thousands}

	// A cell to fill: its value and, when it is a number, the style that formats it
	type cell struct {
		value any
		style int
	}
	text := func(value string) cell { return cell{value: value, style: textFormat} }
	general := func(value float64) cell { return cell{value: value, style: generalNumber} }
	amount := func(value float64) cell { return cell{value: value, style: money} }
	area := func(value float64) cell { return cell{value: value, style: twoDp} }
	count := func(value int) cell { return cell{value: value, style: whole} }

	longestText := map[int]int{} // The length of the longest text or formatted number written in each column

	writeRow := func(row int, cells []cell) error {
		for i, c := range cells {
			if length := displayLength(c.value, c.style, styles); length > longestText[i+1] {
				longestText[i+1] = length
			}
			name, nameErr := excelize.CoordinatesToCellName(i+1, row)
			if nameErr != nil {
				return nameErr
			}
			if err := file.SetCellValue(sheet, name, c.value); err != nil {
				return err
			}
			if c.style != 0 {
				if err := file.SetCellStyle(sheet, name, name, c.style); err != nil {
					return err
				}
			}
		}
		return nil
	}

	// Section 1: Quote Summary
	{
		totalPerSqm := func(total float64) float64 { return divide(total, summary.Sqm) }

		// "Overall Gross Profit %" is a ratio: its template cell is formatted as a percentage
		grossProfitRatio := divide(summary.Profit, summary.DiscSellingPrice)

		cells := []cell{
			text(summary.Client),
			text(summary.FriendlyName),
			count(summary.Number),
			general(summary.ContingencyPerc),
			amount(summary.ShippingPerSqm),
			amount(summary.InstallationPerSqm),
			general(summary.DiscountPerc),
			general(summary.ProfitPerc),
			area(summary.Sqm),
			count(summary.TotalApertures),
			amount(summary.SupplierCost),
			amount(summary.ShippingCost),
			amount(summary.InstallationCost),
			amount(summary.ContingencyCost),
			amount(summary.TotalCost),
			amount(summary.SellingPrice),
			amount(summary.Discount),
			amount(summary.DiscSellingPrice),
			amount(summary.Profit),
			{value: grossProfitRatio}, // keeps the template's percentage format
			amount(totalPerSqm(summary.TotalCost)),
			amount(totalPerSqm(summary.DiscSellingPrice)),
			amount(totalPerSqm(summary.Profit)),
		}
		if err := writeRow(summaryRow, cells); err != nil {
			return nil, err
		}
	}

	// Section 2: Quote Detailed Schedule
	for i, aperture := range apertureList {
		row := NewRow(aperture)

		cells := []cell{
			count(int(row.SKU)),
			text(row.Unit),
			text(row.Room),
			text(row.ApertureType),
			text(row.Glass),
			text(row.Colour),
			{value: row.Width, style: thousands},
			{value: row.Height, style: thousands},
			area(row.Sqm),
			text(row.Comment),
			count(row.Qty),

			amount(row.MatrixCost),
			amount(row.GlassCost),
			amount(row.ColorCost),
			amount(row.NetsCost),
			amount(row.OtherCost),
			amount(row.SupplierCost),
			amount(row.ShippingCost),
			amount(row.InstallationCost),
			amount(row.ContingencyCost),
			amount(row.TotalCost),
			amount(row.DiscSellingPrice),
			amount(row.Profit),

			area(row.TotalSqm),
			amount(row.TotalDiscSellingPrice),
			amount(row.TotalProfit),
			amount(row.LineTotalCost),
			amount(row.TotalSupplierCost),
			amount(row.TotalShippingCost),
			amount(row.TotalInstallationCost),
			amount(row.TotalContingencyCost),

			amount(row.DiscSellingPricePerSqm),
			amount(row.SupplierCostPerSqm),
			amount(row.TotalCostPerSqm),
			amount(row.TotalProfitPerSqm),
		}
		if err := writeRow(firstDetailRow+i, cells); err != nil {
			return nil, err
		}
	}

	// The template's columns are narrow, so long names and comments would be cut off by the next filled cell, and a
	// number that does not fit its column shows as ####. Widen the columns to fit what they received, but never make
	// one narrower than the template made it.
	for column, length := range longestText {
		name, nameErr := excelize.ColumnNumberToName(column)
		if nameErr != nil {
			return nil, nameErr
		}
		current, widthErr := file.GetColWidth(sheet, name)
		if widthErr != nil {
			return nil, widthErr
		}
		if wanted := math.Min(float64(length)+2, maxColumnWidth); wanted > current {
			if err := file.SetColWidth(sheet, name, name, wanted); err != nil {
				return nil, err
			}
		}
	}

	var buffer bytes.Buffer
	if err := file.Write(&buffer); err != nil {
		return nil, err
	}

	return buffer.Bytes(), nil
}

// numberStyles are the ids of the styles whose number format shows decimals or thousands separators.
type numberStyles struct {
	twoDp     int
	money     int
	thousands int
}

// displayLength returns how many characters a value takes up in its cell, to size the column.
func displayLength(value any, style int, styles numberStyles) int {
	switch value := value.(type) {
	case string:
		return utf8.RuneCountInString(value)
	case int:
		if style == styles.thousands {
			return len(groupThousands(strconv.Itoa(value)))
		}
		return len(strconv.Itoa(value))
	case float64:
		switch style {
		case styles.money:
			return len(groupThousands(strconv.FormatFloat(value, 'f', 2, 64)))
		case styles.twoDp:
			return len(strconv.FormatFloat(value, 'f', 2, 64))
		}
		return len(strconv.FormatFloat(value, 'f', -1, 64))
	}

	return 0
}

// groupThousands puts a comma between the thousands of the integer part of a number: -1234567.5 becomes -1,234,567.5.
func groupThousands(number string) string {
	sign := ""
	if strings.HasPrefix(number, "-") {
		sign, number = "-", number[1:]
	}
	integer, rest := number, ""
	if dot := strings.Index(number, "."); dot >= 0 {
		integer, rest = number[:dot], number[dot:]
	}
	for i := len(integer) - 3; i > 0; i -= 3 {
		integer = integer[:i] + "," + integer[i:]
	}

	return sign + integer + rest
}
