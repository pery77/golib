package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
)

// A contact sheet's layout: shot --sheet puts the screenshots side by side,
// each shrunk to a cell at most sheetCellWidth wide and labeled with its
// frame, sheetColumns to a row and sheetFrames to a file, so many frames can
// be looked over in one picture.
const (
	sheetColumns   = 3
	sheetFrames    = 12
	sheetCellWidth = 640
	sheetGap       = 4
	sheetDigit     = 3 // how many pixels a pixel of a label's digit takes
)

// contactSheets joins the screenshots of frames that are in folder into
// sheet.png, or sheet-1.png, sheet-2.png and so on when one sheet can't hold
// them, and reports each. shownFolder is the folder as the output names it.
func (c *cli) contactSheets(folder, shownFolder string, frames []int) {
	type shot struct {
		frame   int
		picture image.Image
	}
	var shots []shot
	for _, frame := range frames {
		picture, err := loadPNG(filepath.Join(folder, fmt.Sprintf("frame-%06d.png", frame)))
		if err != nil {
			continue // shot has already said this frame is missing
		}
		shots = append(shots, shot{frame, picture})
	}
	if len(shots) == 0 {
		c.check("fail", "sheet: there are no screenshots to put on one")
		return
	}
	// Every cell is the size the first screenshot shrinks to: they are all the
	// screen's size.
	size := shots[0].picture.Bounds().Size()
	cellWidth, cellHeight := size.X, size.Y
	if cellWidth > sheetCellWidth {
		cellWidth, cellHeight = sheetCellWidth, max(1, size.Y*sheetCellWidth/size.X)
	}
	sheets := (len(shots) + sheetFrames - 1) / sheetFrames
	for s := range sheets {
		page := shots[s*sheetFrames : min(len(shots), (s+1)*sheetFrames)]
		columns := min(sheetColumns, len(page))
		rows := (len(page) + columns - 1) / columns
		sheet := image.NewRGBA(image.Rect(0, 0, columns*(cellWidth+sheetGap)-sheetGap, rows*(cellHeight+sheetGap)-sheetGap))
		draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{40, 40, 40, 255}), image.Point{}, draw.Src)
		for i, shot := range page {
			x, y := (i%columns)*(cellWidth+sheetGap), (i/columns)*(cellHeight+sheetGap)
			shrinkInto(sheet, image.Rect(x, y, x+cellWidth, y+cellHeight), shot.picture)
			drawLabel(sheet, x, y, strconv.Itoa(shot.frame))
		}
		name := "sheet.png"
		if sheets > 1 {
			name = fmt.Sprintf("sheet-%d.png", s+1)
		}
		if err := savePNG(filepath.Join(folder, name), sheet); err != nil {
			c.check("fail", fmt.Sprintf("sheet: cannot write %s/%s: %v", shownFolder, name, err))
			continue
		}
		c.check("ok", fmt.Sprintf("sheet of frames %d to %d: %s/%s", page[0].frame, page[len(page)-1].frame, shownFolder, name))
	}
}

// shrinkInto draws source into the cell of sheet, each pixel of the cell the
// average of the pixels of source it covers, so small text stays readable. A
// see-through pixel is drawn over black.
func shrinkInto(sheet *image.RGBA, cell image.Rectangle, source image.Image) {
	bounds := source.Bounds()
	width, height := cell.Dx(), cell.Dy()
	for y := range height {
		y0 := bounds.Min.Y + y*bounds.Dy()/height
		y1 := max(y0+1, bounds.Min.Y+(y+1)*bounds.Dy()/height)
		for x := range width {
			x0 := bounds.Min.X + x*bounds.Dx()/width
			x1 := max(x0+1, bounds.Min.X+(x+1)*bounds.Dx()/width)
			var red, green, blue, count uint32
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, b, _ := source.At(sx, sy).RGBA() // premultiplied: over black already
					red, green, blue, count = red+r>>8, green+g>>8, blue+b>>8, count+1
				}
			}
			sheet.SetRGBA(cell.Min.X+x, cell.Min.Y+y, color.RGBA{uint8(red / count), uint8(green / count), uint8(blue / count), 255})
		}
	}
}

// sheetDigits are the digits 0 to 9, 3 pixels by 5, a row to a string.
var sheetDigits = [10][5]string{
	{"###", "# #", "# #", "# #", "###"},
	{" # ", "## ", " # ", " # ", "###"},
	{"###", "  #", "###", "#  ", "###"},
	{"###", "  #", "###", "  #", "###"},
	{"# #", "# #", "###", "  #", "  #"},
	{"###", "#  ", "###", "  #", "###"},
	{"###", "#  ", "###", "# #", "###"},
	{"###", "  #", "  #", "  #", "  #"},
	{"###", "# #", "###", "# #", "###"},
	{"###", "# #", "###", "  #", "###"},
}

// drawLabel writes digits in yellow on a black box at the top-left corner of
// the cell at x, y.
func drawLabel(sheet *image.RGBA, x, y int, digits string) {
	const d = sheetDigit
	box := image.Rect(x, y, x+(len(digits)*4+1)*d, y+7*d)
	draw.Draw(sheet, box.Intersect(sheet.Bounds()), image.NewUniform(color.RGBA{0, 0, 0, 255}), image.Point{}, draw.Src)
	yellow := image.NewUniform(color.RGBA{255, 230, 0, 255})
	for i, digit := range digits {
		for row, line := range sheetDigits[digit-'0'] {
			for column, pixel := range line {
				if pixel != '#' {
					continue
				}
				px, py := x+(1+i*4+column)*d, y+(1+row)*d
				draw.Draw(sheet, image.Rect(px, py, px+d, py+d).Intersect(sheet.Bounds()), yellow, image.Point{}, draw.Src)
			}
		}
	}
}

func loadPNG(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return png.Decode(file)
}

func savePNG(path string, picture image.Image) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(file, picture); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
