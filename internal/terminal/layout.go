package terminal

import "math"

// Layout places a desktop of Width×Height pixels into terminal cells and maps cells back to
// desktop pixels. Column and Row are 1-based.
type Layout struct {
	Column, Row, Columns, Rows int
	PixelWidth, PixelHeight    float64 // drawn size in terminal pixels
	CellWidth, CellHeight      float64
	Width, Height              int // desktop size
}

// Fit centres the desktop in a terminal of columns×rows cells, keeping the last row for status.
func Fit(width, height, columns, rows int, cellWidth, cellHeight float64) Layout {
	return FitRegion(width, height, 1, 1, columns, rows-1, cellWidth, cellHeight)
}

// FitRegion fits and centres the desktop inside the given region of cells.
func FitRegion(width, height, column, row, columns, rows int, cellWidth, cellHeight float64) Layout {
	l := Layout{Width: max(1, width), Height: max(1, height), CellWidth: cellWidth, CellHeight: cellHeight}
	availableColumns, availableRows := max(1, columns), max(1, rows)
	w, h := float64(l.Width), float64(l.Height)
	heightLimited := float64(availableRows)*cellHeight/h <= float64(availableColumns)*cellWidth/w
	if heightLimited {
		l.Rows = availableRows
		l.PixelHeight = float64(availableRows) * cellHeight
		l.PixelWidth = l.PixelHeight * w / h
		l.Columns = max(1, int(math.Ceil(l.PixelWidth/cellWidth)))
	} else {
		l.Columns = availableColumns
		l.PixelWidth = float64(availableColumns) * cellWidth
		l.PixelHeight = l.PixelWidth * h / w
		l.Rows = max(1, int(math.Ceil(l.PixelHeight/cellHeight)))
	}
	l.Column = max(1, column+(availableColumns-l.Columns)/2)
	l.Row = max(1, row+(availableRows-l.Rows)/2)
	return l
}

// Point maps the centre of a cell to a desktop pixel. ok is false outside the drawn image.
func (l Layout) Point(column, row int) (x, y int, ok bool) {
	px := (float64(column-l.Column) + 0.5) * l.CellWidth
	py := (float64(row-l.Row) + 0.5) * l.CellHeight
	if px < 0 || py < 0 || px >= l.PixelWidth || py >= l.PixelHeight {
		return 0, 0, false
	}
	x = min(l.Width-1, int(px*float64(l.Width)/l.PixelWidth))
	y = min(l.Height-1, int(py*float64(l.Height)/l.PixelHeight))
	return x, y, true
}

// Clamp maps a cell to the nearest desktop pixel, for drags that leave the image.
func (l Layout) Clamp(column, row int) (x, y int) {
	px := (float64(column-l.Column) + 0.5) * l.CellWidth
	py := (float64(row-l.Row) + 0.5) * l.CellHeight
	x = int(px * float64(l.Width) / l.PixelWidth)
	y = int(py * float64(l.Height) / l.PixelHeight)
	return max(0, min(l.Width-1, x)), max(0, min(l.Height-1, y))
}
