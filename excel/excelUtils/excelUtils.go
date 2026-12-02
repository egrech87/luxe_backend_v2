// Package excelUtils has what the Excel reports have in common: filling a template with plain-styled values,
// making room for more rows, and widening the columns to fit what was written.
package excelUtils

import (
	"bytes"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pkg/errors"
	"github.com/xuri/excelize/v2"
)

// Kind says how a value is shown in its cell.
type Kind int

const (
	Text      Kind = iota // A text
	General               // A number as it is, e.g. 12.5
	Whole                 // A whole number without thousands separator, e.g. 2000
	Thousands             // A whole number with thousands separator, e.g. 2,000
	TwoDp                 // A number with 2 decimals, e.g. 12.50
	Money                 // A number with 2 decimals and thousands separators, e.g. 1,234.50
	Percent               // A ratio shown as a percentage, e.g. 0.25 as 25%
)

// Excel's built-in number format ids
var numberFormats = map[Kind]int{
	Text:      49, // @
	General:   0,  // General
	Whole:     1,  // 0
	Thousands: 3,  // #,##0
	TwoDp:     2,  // 0.00
	Money:     4,  // #,##0.00
	Percent:   9,  // 0%
}

// MaxColumnWidth is the widest a column is made to fit its content.
const MaxColumnWidth = 45

// Cell is a value and the way it is shown.
type Cell struct {
	Value any
	Kind  Kind
}

// Convenience constructors for cells
func TextCell(value string) Cell     { return Cell{Value: value, Kind: Text} }
func GeneralCell(value float64) Cell { return Cell{Value: value, Kind: General} }
func WholeCell(value int) Cell       { return Cell{Value: value, Kind: Whole} }
func ThousandsCell(value int) Cell   { return Cell{Value: value, Kind: Thousands} }
func TwoDpCell(value float64) Cell   { return Cell{Value: value, Kind: TwoDp} }
func MoneyCell(value float64) Cell   { return Cell{Value: value, Kind: Money} }
func PercentCell(value float64) Cell { return Cell{Value: value, Kind: Percent} }

// Divide returns a / b, or 0 when b is 0 (for example an area of 0 has no per square metre figures).
func Divide(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

// Sheet is the first sheet of a workbook that was opened from a template.
type Sheet struct {
	file    *excelize.File
	name    string
	styles  map[Kind]int
	longest map[int]int // The length of the longest text or formatted number written in each column
}

// Open opens the template and prepares the styles of the values to write.
//
// The templates give every column the heading style (bold and underlined) as its default, and the cells of the data rows
// inherit it. Every value written gets an explicit plain style so that the data does not look like a heading.
func Open(template []byte) (*Sheet, error) {
	file, err := excelize.OpenReader(bytes.NewReader(template))
	if err != nil {
		return nil, errors.Wrap(err, "failed to open the Excel template")
	}

	sheet := &Sheet{
		file:    file,
		name:    file.GetSheetName(file.GetActiveSheetIndex()),
		styles:  map[Kind]int{},
		longest: map[int]int{},
	}

	plainFont := &excelize.Font{Family: "Aptos Narrow", Size: 11}
	for kind, numberFormat := range numberFormats {
		id, err := file.NewStyle(&excelize.Style{NumFmt: numberFormat, Font: plainFont})
		if err != nil {
			file.Close()
			return nil, err
		}
		sheet.styles[kind] = id
	}

	return sheet, nil
}

// Close releases the workbook.
func (s *Sheet) Close() error {
	return s.file.Close()
}

// InsertRows makes room for count more rows before the given row. The rows below move down, together with their
// formatting, merged cells and row heights.
func (s *Sheet) InsertRows(before, count int) error {
	if count <= 0 {
		return nil
	}
	return s.file.InsertRows(s.name, before, count)
}

// WriteRow writes the cells of a row, starting in column A.
func (s *Sheet) WriteRow(row int, cells []Cell) error {
	for i, cell := range cells {
		name, err := excelize.CoordinatesToCellName(i+1, row)
		if err != nil {
			return err
		}
		if err := s.file.SetCellValue(s.name, name, cell.Value); err != nil {
			return err
		}
		if err := s.file.SetCellStyle(s.name, name, name, s.styles[cell.Kind]); err != nil {
			return err
		}

		if length := displayLength(cell.Value, cell.Kind); length > s.longest[i+1] {
			s.longest[i+1] = length
		}
	}

	return nil
}

// Bytes widens the columns to fit what was written and returns the Excel file.
//
// The templates' columns are narrow, so long names and comments would be cut off by the next filled cell, and a number
// that does not fit its column shows as ####. A column is never made narrower than the template made it.
func (s *Sheet) Bytes() ([]byte, error) {
	for column, length := range s.longest {
		name, err := excelize.ColumnNumberToName(column)
		if err != nil {
			return nil, err
		}
		current, err := s.file.GetColWidth(s.name, name)
		if err != nil {
			return nil, err
		}
		if wanted := math.Min(float64(length)+2, MaxColumnWidth); wanted > current {
			if err := s.file.SetColWidth(s.name, name, name, wanted); err != nil {
				return nil, err
			}
		}
	}

	var buffer bytes.Buffer
	if err := s.file.Write(&buffer); err != nil {
		return nil, err
	}

	return buffer.Bytes(), nil
}

// displayLength returns how many characters a value takes up in its cell, to size the column.
func displayLength(value any, kind Kind) int {
	switch value := value.(type) {
	case string:
		return utf8.RuneCountInString(value)
	case int:
		if kind == Thousands {
			return len(groupThousands(strconv.Itoa(value)))
		}
		return len(strconv.Itoa(value))
	case float64:
		switch kind {
		case Money:
			return len(groupThousands(strconv.FormatFloat(value, 'f', 2, 64)))
		case TwoDp:
			return len(strconv.FormatFloat(value, 'f', 2, 64))
		case Percent:
			return len(strconv.FormatFloat(value*100, 'f', 0, 64)) + 1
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
