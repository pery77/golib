package main

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
)

// compareShots compares each screenshot of frames in folder with the one of
// the same frame in other, the desktop's shots with the web's or the other
// way round, and says how many pixels differ. For a frame that differs, it
// saves frame-NNNNNN-diff.png beside the screenshot: the picture dimmed, with
// the pixels that differ in red.
func (c *cli) compareShots(folder, shownFolder, other, shownOther string, frames []int) {
	for _, frame := range frames {
		name := fmt.Sprintf("frame-%06d.png", frame)
		mine, err := loadPNG(filepath.Join(folder, name))
		if err != nil {
			continue // shot has already said this frame is missing
		}
		theirs, err := loadPNG(filepath.Join(other, name))
		if err != nil {
			c.check("fail", fmt.Sprintf("compare: there is no %s/%s to compare frame %d with: take it first", shownOther, name, frame))
			continue
		}
		if mine.Bounds().Size() != theirs.Bounds().Size() {
			c.check("fail", fmt.Sprintf("compare: frame %d is %v here and %v in %s: take both at the same --scale", frame, mine.Bounds().Size(), theirs.Bounds().Size(), shownOther))
			continue
		}
		differ, diff := diffPictures(mine, theirs)
		if differ == 0 {
			c.check("ok", fmt.Sprintf("frame %d: the same pixels as %s/%s", frame, shownOther, name))
			continue
		}
		diffName := fmt.Sprintf("frame-%06d-diff.png", frame)
		if err := savePNG(filepath.Join(folder, diffName), diff); err != nil {
			c.check("fail", fmt.Sprintf("compare: cannot write %s/%s: %v", shownFolder, diffName, err))
			continue
		}
		total := mine.Bounds().Dx() * mine.Bounds().Dy()
		c.check("warn", fmt.Sprintf("frame %d: %d of %d pixels differ from %s/%s (%.2f%%), in red in %s/%s",
			frame, differ, total, shownOther, name, 100*float64(differ)/float64(total), shownFolder, diffName))
	}
}

// diffPictures counts the pixels in which a and b, of the same size, differ,
// and returns a picture of a dimmed with those pixels in red.
func diffPictures(a, b image.Image) (int, *image.RGBA) {
	bounds := a.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	differ := 0
	ob := b.Bounds().Min
	for y := range bounds.Dy() {
		for x := range bounds.Dx() {
			ar, ag, ab, aa := a.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			br, bg, bb, ba := b.At(ob.X+x, ob.Y+y).RGBA()
			if ar>>8 != br>>8 || ag>>8 != bg>>8 || ab>>8 != bb>>8 || aa>>8 != ba>>8 {
				differ++
				out.SetRGBA(x, y, color.RGBA{255, 0, 0, 255})
				continue
			}
			gray := uint8((ar>>8 + ag>>8 + ab>>8) / 3 / 3)
			out.SetRGBA(x, y, color.RGBA{gray, gray, gray, 255})
		}
	}
	return differ, out
}
