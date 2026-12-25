package preview

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // Uploads are JPEG, PNG or WebP.
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	uploadsPath = "/api/v1/uploads/"
	// The upload handler accepts 2 MB.
	maxPhotoBytes = 4 << 20
	// A small file can unpack to gigabytes. Phone photos have 12 megapixels.
	maxPhotoPixels = 16_000_000
	maxPhotoSide   = 10_000
)

// uploadName returns the file name of a card's background image, or "" when
// the card has none or it lies somewhere else. The server never fetches a
// remote image.
func uploadName(customData string) string {
	var data struct {
		BackgroundImage any `json:"backgroundImage"`
	}
	if json.Unmarshal([]byte(customData), &data) != nil {
		return ""
	}
	url, _ := data.BackgroundImage.(string)
	name, ok := strings.CutPrefix(strings.TrimSpace(url), uploadsPath)
	if !ok || name == "" || !fs.ValidPath(name) || strings.ContainsAny(name, `/\%?#`) {
		return ""
	}
	return name
}

// withoutDecorations reports whether the host turned the card's decorations
// off. They are on unless customData says otherwise.
func withoutDecorations(customData string) bool {
	var data struct {
		Decorations any `json:"decorations"`
	}
	return json.Unmarshal([]byte(customData), &data) == nil && data.Decorations == false
}

// designChoices returns the colourway and the card title that a host chose for
// an illustrated design. Both may be empty.
func designChoices(customData string) (colorway, title string) {
	var data struct {
		Colorway any `json:"colorway"`
		Title    any `json:"title"`
	}
	if json.Unmarshal([]byte(customData), &data) != nil {
		return "", ""
	}
	colorway, _ = data.Colorway.(string)
	title, _ = data.Title.(string)
	return colorway, title
}

// statUpload identifies the current contents of an upload.
func statUpload(dir, name string) string {
	f, err := openUpload(dir, name)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s/%d/%d", name, info.Size(), info.ModTime().UnixNano())
}

// openUpload opens a regular file directly inside dir, never outside it.
func openUpload(dir, name string) (*os.File, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	if info, err := root.Lstat(name); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	return root.Open(name)
}

// loadUpload decodes an upload and crops it to the size of the picture.
func loadUpload(dir, name string) (*image.RGBA, error) {
	f, err := openUpload(dir, name)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPhotoBytes+1))
	_ = f.Close()
	if err != nil {
		return nil, err
	}
	if len(data) > maxPhotoBytes {
		return nil, errors.New("image file too large")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	limit := maxPhotoPixels
	if cfg.ColorModel == color.RGBA64Model || cfg.ColorModel == color.NRGBA64Model {
		limit /= 2 // Twice the memory per pixel.
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxPhotoSide || cfg.Height > maxPhotoSide || cfg.Width*cfg.Height > limit {
		return nil, fmt.Errorf("image dimensions %dx%d not supported", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	turn := 1
	if format == "jpeg" {
		turn = exifOrientation(data)
	}
	return cover(img, turn), nil
}

// cover scales an image to fill the picture and cuts off the rest, as CSS
// background-size: cover does.
func cover(src image.Image, orientation int) *image.RGBA {
	w, h := Width, Height
	if orientation >= 5 {
		w, h = h, w // Stored on its side: scale first, then turn.
	}
	b := src.Bounds()
	crop := b
	if b.Dx()*h > b.Dy()*w {
		cw := max(b.Dy()*w/h, 1)
		crop.Min.X += (b.Dx() - cw) / 2
		crop.Max.X = crop.Min.X + cw
	} else {
		ch := max(b.Dx()*h/w, 1)
		crop.Min.Y += (b.Dy() - ch) / 2
		crop.Max.Y = crop.Min.Y + ch
	}
	scaled := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(scaled, scaled.Rect, image.White, image.Point{}, draw.Src)
	draw.BiLinear.Scale(scaled, scaled.Rect, src, crop, draw.Over, nil)
	if orientation <= 1 {
		return scaled
	}

	out := image.NewRGBA(image.Rect(0, 0, Width, Height))
	for y := range Height {
		for x := range Width {
			sx, sy := x, y
			switch orientation {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			copy(out.Pix[out.PixOffset(x, y):][:4], scaled.Pix[scaled.PixOffset(sx, sy):][:4])
		}
	}
	return out
}

// soften blurs by scaling down and back up.
func soften(src image.Image, factor int) *image.RGBA {
	small := image.NewRGBA(image.Rect(0, 0, Width/factor, Height/factor))
	draw.BiLinear.Scale(small, small.Rect, src, src.Bounds(), draw.Src, nil)
	out := image.NewRGBA(image.Rect(0, 0, Width, Height))
	draw.CatmullRom.Scale(out, out.Rect, small, small.Rect, draw.Src, nil)
	return out
}

// exifOrientation reads how a camera held the picture (1 to 8, 1 is upright).
// Browsers turn photos by it, and Go's decoder does not.
func exifOrientation(jpeg []byte) int {
	for i := 2; i+4 <= len(jpeg) && jpeg[i] == 0xFF; {
		marker, size := jpeg[i+1], int(binary.BigEndian.Uint16(jpeg[i+2:]))
		if marker == 0xDA || size < 2 || i+2+size > len(jpeg) {
			break
		}
		seg := jpeg[i+4 : i+2+size]
		i += 2 + size
		tiff, ok := bytes.CutPrefix(seg, []byte("Exif\x00\x00"))
		if marker != 0xE1 || !ok || len(tiff) < 8 {
			continue
		}
		var order binary.ByteOrder = binary.BigEndian
		if tiff[0] == 'I' {
			order = binary.LittleEndian
		}
		at := int64(order.Uint32(tiff[4:]))
		if at+2 > int64(len(tiff)) {
			return 1
		}
		entries := tiff[at+2:]
		for n := int(order.Uint16(tiff[at:])); n > 0 && len(entries) >= 12; n-- {
			if order.Uint16(entries) == 0x0112 {
				if v := int(order.Uint16(entries[8:])); v >= 1 && v <= 8 {
					return v
				}
				return 1
			}
			entries = entries[12:]
		}
		return 1
	}
	return 1
}
