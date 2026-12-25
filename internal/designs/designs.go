// Package designs holds the illustrated invitations: what the server knows
// about each one, and the pictures and fonts for its link preview. The web app
// has the drawings themselves. `npm run designs` in web/ writes everything next
// to this file.
package designs

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"sync"

	"golang.org/x/image/webp"
)

//go:embed designs.json art fonts
var files embed.FS

// Design is one illustrated invitation.
type Design struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Look describes the drawing in a sentence.
	Look string `json:"look"`
	// Source identifies the drawing. It changes when the drawing does.
	Source    string     `json:"source"`
	Colorways []Colorway `json:"colorways"`
	Heading   Style      `json:"heading"`
	Title     Style      `json:"title"`
	Details   Style      `json:"details"`
	// Box is the place for text in the wide picture: x, y, width and height.
	Box   [4]float64 `json:"box"`
	Align string     `json:"align"`
}

// Colorway is one set of colours. The first is the design's own.
type Colorway struct {
	Name   string `json:"name"`
	Ink    string `json:"ink"`
	Accent string `json:"accent"`
	Paper  string `json:"paper"`
}

// Style is how a part of the text is set.
type Style struct {
	Font   string `json:"font"`
	Weight int    `json:"weight"`
	Upper  bool   `json:"upper"`
	// Max is the largest size on a card 500 wide.
	Max float64 `json:"max"`
}

// All returns every design, ordered by ID.
var All = sync.OnceValue(func() []Design {
	data, err := files.ReadFile("designs.json")
	var list []Design
	if err == nil {
		err = json.Unmarshal(data, &list)
	}
	if err != nil {
		panic("designs: " + err.Error())
	}
	return list
})

var byID = sync.OnceValue(func() map[string]*Design {
	m := map[string]*Design{}
	for i := range All() {
		m[All()[i].ID] = &All()[i]
	}
	return m
})

// Find returns the design with an ID, or nil.
func Find(id string) *Design { return byID()[id] }

// Colorway returns the position of the colourway with a name, or 0.
func (d *Design) Colorway(name string) int {
	for i, c := range d.Colorways {
		if c.Name == name {
			return i
		}
	}
	return 0
}

// Picture returns the wide drawing in one colourway, without any text.
func (d *Design) Picture(colorway int) (image.Image, error) {
	data, err := files.ReadFile(fmt.Sprintf("art/%s.%d.webp", d.ID, colorway))
	if err != nil {
		return nil, err
	}
	img, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if yuv, ok := img.(*image.YCbCr); ok {
		return fullRange(yuv), nil
	}
	return img, nil
}

// fullRange converts the pixels of a lossy WebP. They use the narrow range of
// video, from 16 to 235, but Go reads them as if they came from a JPEG: black
// turns grey and all colours pale.
func fullRange(src *image.YCbCr) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(b)
	clip := func(v int32) uint8 { return uint8(min(max(v>>16, 0), 255)) }
	for y := b.Min.Y; y < b.Max.Y; y++ {
		out := dst.Pix[dst.PixOffset(b.Min.X, y):]
		for x := b.Min.X; x < b.Max.X; x++ {
			c := src.COffset(x, y)
			// BT.601 in units of 1/65536, with half a step for rounding.
			l := (int32(src.Y[src.YOffset(x, y)])-16)*76309 + 1<<15
			cb, cr := int32(src.Cb[c])-128, int32(src.Cr[c])-128
			i := (x - b.Min.X) * 4
			out[i], out[i+1], out[i+2], out[i+3] = clip(l+104597*cr), clip(l-25675*cb-53279*cr), clip(l+132201*cb), 255
		}
	}
	return dst
}

// Font returns the TrueType files of a font, which together have its letters.
// It returns none for the fonts that the server has anyway.
func Font(name string, weight int) ([][]byte, error) {
	var fonts [][]byte
	for _, subset := range []string{"latin", "latin-ext"} {
		packed, err := files.Open(fmt.Sprintf("fonts/%s-%d.%s.ttf.gz", name, weight, subset))
		if err != nil {
			continue
		}
		data, err := unzip(packed)
		if err != nil {
			return nil, fmt.Errorf("font %s: %w", name, err)
		}
		fonts = append(fonts, data)
	}
	return fonts, nil
}

func unzip(file io.ReadCloser) ([]byte, error) {
	defer func() { _ = file.Close() }()
	zr, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(zr)
}
