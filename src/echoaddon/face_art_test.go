package echoaddon

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"testing"
)

func TestLowerSmileClearsPresetTargetsInBothViews(t *testing.T) {
	// TECHO5 lays the same canvas in the fullscreen face and the bounded Add-ons
	// page. The background covers (center-crops), while controls grow to 60 px.
	for _, room := range []image.Rectangle{image.Rect(0, 0, 960, 480), image.Rect(14, 74, 946, 466)} {
		for _, style := range []faceStyle{pixelatedStyle, smoothStyle} {
			_, _, awake, dozing := styleFrames(style)
			for i, data := range [][]byte{awake, dozing} {
				im, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				var lips image.Rectangle
				for y := 0; y < 240; y++ {
					for x := 188; x < 292; x++ {
						_, g, _, _ := im.At(x, y).RGBA()
						if g>>8 >= 120 {
							lips = lips.Union(image.Rect(x, y, x+1, y+1))
						}
					}
				}
				if lips.Empty() {
					t.Fatal("expected a lower smile")
				}
				s := math.Max(float64(room.Dx())/480, float64(room.Dy())/240)
				x := float64(room.Min.X) + (float64(room.Dx())-480*s)/2
				y := float64(room.Min.Y) + (float64(room.Dy())-240*s)/2
				stroke := image.Rect(int(math.Floor(x+s*float64(lips.Min.X))), int(math.Floor(y+s*float64(lips.Min.Y))), int(math.Ceil(x+s*float64(lips.Max.X))), int(math.Ceil(y+s*float64(lips.Max.Y)))).Inset(-2)
				for _, slot := range faceScene(faceState{style: style, dozing: i == 1}).Slots {
					if slot.ID != "timer_1m" && slot.ID != "timer_5m" {
						continue
					}
					b := slot.Box
					px := func(v float64) int { return room.Min.X + int(math.Round(v*float64(room.Dx()))) }
					py := func(v float64) int { return room.Min.Y + int(math.Round(v*float64(room.Dy()))) }
					x0, y0, x1, y1 := px(b[0]), py(b[1]), px(b[0]+b[2]), py(b[1]+b[3])
					w, h := max(x1-x0, 60), max(y1-y0, 60)
					x0, y0 = max(room.Min.X, min(room.Max.X-w, x0+(x1-x0)/2-w/2)), max(room.Min.Y, min(room.Max.Y-h, y0+(y1-y0)/2-h/2))
					box := image.Rect(x0, y0, x0+w, y0+h)
					if !box.In(room) || box.Overlaps(stroke) {
						t.Errorf("%s %s (dozing %t) in %v: target %v conflicts with smile %v", style, slot.ID, i == 1, room, box, stroke)
					}
				}
			}
		}
	}
}

func TestStyledFaceArtworkHasUprightEyesAndLowerSmile(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		want [3]image.Rectangle
	}{
		{"pixelated-awake", pixelatedAwake, [3]image.Rectangle{image.Rect(96, 36, 179, 137), image.Rect(10, 165, 93, 200), image.Rect(8, 18, 91, 137)}},
		{"pixelated-dozing", pixelatedDozing, [3]image.Rectangle{image.Rect(96, 54, 185, 119), image.Rect(22, 176, 87, 193), image.Rect(8, 48, 97, 119)}},
		{"smooth-awake", smoothAwake, [3]image.Rectangle{image.Rect(96, 35, 180, 136), image.Rect(7, 166, 97, 199), image.Rect(8, 19, 92, 136)}},
		{"smooth-dozing", smoothDozing, [3]image.Rectangle{image.Rect(93, 55, 183, 122), image.Rect(19, 173, 87, 195), image.Rect(5, 50, 95, 122)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			im, err := png.Decode(bytes.NewReader(tc.data))
			if err != nil {
				t.Fatal(err)
			}
			if im.Bounds() != image.Rect(0, 0, 480, 240) {
				t.Fatalf("unexpected frame dimensions: %v", im.Bounds())
			}
			// Check the luminous strokes, not the soft glow. The center region
			// contains only the smile; an added nose would extend its bounds.
			for i, region := range [3]image.Rectangle{image.Rect(0, 0, 188, 240), image.Rect(188, 0, 292, 240), image.Rect(292, 0, 480, 240)} {
				var bounds image.Rectangle
				for y := region.Min.Y; y < region.Max.Y; y++ {
					for x := region.Min.X; x < region.Max.X; x++ {
						_, g, _, _ := im.At(x, y).RGBA()
						if g>>8 >= 120 {
							bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
						}
					}
				}
				if got := bounds.Sub(region.Min); got != tc.want[i] {
					t.Errorf("region %d stroke bounds %v, want %v", i, got, tc.want[i])
				}
			}
		})
	}
}
