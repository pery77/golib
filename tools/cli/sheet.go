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
	"strings"
	"time"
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

	// sheetLabelHeight is the strip under each picture that holds its number.
	sheetLabelHeight = 7 * sheetDigit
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
		// Each cell is the picture and, under it, a strip with its frame number,
		// so the number covers nothing the game drew, such as its score.
		rowHeight := cellHeight + sheetLabelHeight
		sheet := image.NewRGBA(image.Rect(0, 0, columns*(cellWidth+sheetGap)-sheetGap, rows*(rowHeight+sheetGap)-sheetGap))
		draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{40, 40, 40, 255}), image.Point{}, draw.Src)
		for i, shot := range page {
			x, y := (i%columns)*(cellWidth+sheetGap), (i/columns)*(rowHeight+sheetGap)
			shrinkInto(sheet, image.Rect(x, y, x+cellWidth, y+cellHeight), shot.picture)
			drawLabel(sheet, x, y+cellHeight, cellWidth, strconv.Itoa(shot.frame))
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

// drawLabel writes digits in yellow on a black strip width wide at x, y,
// under a picture.
func drawLabel(sheet *image.RGBA, x, y, width int, digits string) {
	const d = sheetDigit
	strip := image.Rect(x, y, x+width, y+sheetLabelHeight)
	draw.Draw(sheet, strip.Intersect(sheet.Bounds()), image.NewUniform(color.RGBA{0, 0, 0, 255}), image.Point{}, draw.Src)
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

// shotAfter is what shot makes from the screenshots once they are saved: a
// contact sheet, and the same part of each enlarged.
type shotAfter struct {
	out     string        // the folder to save in, instead of build/<game>/shots/; "" for that one
	timeout time.Duration // how long the game may run; 0 for the default
	sheet   bool
	compare bool // with the other kind of shots: the web's for the desktop's, and the other way round
	crop  image.Rectangle // in the screen's pixels; empty for none
}

// afterShots makes what after asks for from the screenshots of frames in
// folder, which were saved scale times the screen's size.
func (c *cli) afterShots(folder, shownFolder, other, shownOther string, frames []int, scale int, after shotAfter) {
	if after.compare {
		c.compareShots(folder, shownFolder, other, shownOther, frames)
	}
	if !after.crop.Empty() {
		a := after.crop
		c.crops(folder, shownFolder, frames, image.Rect(a.Min.X*scale, a.Min.Y*scale, a.Max.X*scale, a.Max.Y*scale))
	}
	if after.sheet {
		c.contactSheets(folder, shownFolder, frames)
	}
}

// parseCrop reads --crop's x,y,width,height.
func parseCrop(text string) (image.Rectangle, bool) {
	fields := strings.Split(text, ",")
	if len(fields) != 4 {
		return image.Rectangle{}, false
	}
	var n [4]int
	for i, field := range fields {
		v, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil || v < 0 || (i >= 2 && v == 0) {
			return image.Rectangle{}, false
		}
		n[i] = v
	}
	return image.Rect(n[0], n[1], n[0]+n[2], n[1]+n[3]), true
}

// cropWidth is about how wide shot --crop makes its pictures: a small part is
// enlarged by whole numbers, up to cropMaxZoom, so its text can be read.
const (
	cropWidth   = 960
	cropMaxZoom = 4
)

// crops saves, beside each screenshot of frames, frame-NNNNNN-crop.png: the
// part area of it, in the picture's pixels, enlarged by a whole number with
// nearest-neighbour sampling, so it shows exactly the pixels the game drew.
func (c *cli) crops(folder, shownFolder string, frames []int, area image.Rectangle) {
	zoom := max(1, min(cropMaxZoom, cropWidth/area.Dx()))
	for _, frame := range frames {
		picture, err := loadPNG(filepath.Join(folder, fmt.Sprintf("frame-%06d.png", frame)))
		if err != nil {
			continue // shot has already said this frame is missing
		}
		part := area.Intersect(picture.Bounds())
		if part.Empty() {
			c.check("fail", fmt.Sprintf("crop: %d,%d,%d,%d is outside frame %d's picture, %dx%d", area.Min.X, area.Min.Y, area.Dx(), area.Dy(), frame, picture.Bounds().Dx(), picture.Bounds().Dy()))
			continue
		}
		out := image.NewRGBA(image.Rect(0, 0, part.Dx()*zoom, part.Dy()*zoom))
		for y := range out.Bounds().Dy() {
			for x := range out.Bounds().Dx() {
				out.Set(x, y, picture.At(part.Min.X+x/zoom, part.Min.Y+y/zoom))
			}
		}
		name := fmt.Sprintf("frame-%06d-crop.png", frame)
		if err := savePNG(filepath.Join(folder, name), out); err != nil {
			c.check("fail", fmt.Sprintf("crop: cannot write %s/%s: %v", shownFolder, name, err))
			continue
		}
		c.check("ok", fmt.Sprintf("crop of frame %d, enlarged %d times: %s/%s", frame, zoom, shownFolder, name))
	}
}

// emptyShots makes folder ready for new screenshots. build/<game>/shots/ is
// emptied; a folder of --out's only loses what an earlier shot left there,
// frame-*, sheet*.png, so it can sit among other files.
func (c *cli) emptyShots(folder string, own bool) error {
	if !own {
		if err := os.RemoveAll(folder); err != nil {
			return err
		}
		return os.MkdirAll(folder, 0o755)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.Type().IsRegular() && (strings.HasPrefix(name, "frame-") || (strings.HasPrefix(name, "sheet") && strings.HasSuffix(name, ".png"))) {
			if err := os.Remove(filepath.Join(folder, name)); err != nil {
				return err
			}
		}
	}
	return nil
}
