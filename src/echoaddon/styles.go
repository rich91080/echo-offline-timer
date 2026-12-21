package echoaddon

import (
	"context"
	_ "embed"
	"io"
	"os"
	"path/filepath"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

type faceStyle string

const (
	originalStyle  faceStyle = "original"
	pixelatedStyle faceStyle = "pixelated"
	smoothStyle    faceStyle = "smooth"
)

//go:embed art/pixelated-awake.png
var pixelatedAwake []byte

//go:embed art/pixelated-dozing.png
var pixelatedDozing []byte

//go:embed art/smooth-awake.png
var smoothAwake []byte

//go:embed art/smooth-dozing.png
var smoothDozing []byte

func styleFromTouch(id string) faceStyle {
	switch id {
	case "face_original":
		return originalStyle
	case "face_pixelated":
		return pixelatedStyle
	case "face_smooth":
		return smoothStyle
	}
	return ""
}

func readFaceStyle(dir string) faceStyle {
	if dir == "" {
		return originalStyle
	}
	name := filepath.Join(dir, "echo-face-style")
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16 {
		return originalStyle
	}
	file, err := os.Open(name)
	if err != nil {
		return originalStyle
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 17))
	if err == nil {
		switch style := faceStyle(data); style {
		case originalStyle, pixelatedStyle, smoothStyle:
			return style
		}
	}
	return originalStyle
}

func saveFaceStyle(dir string, style faceStyle) error {
	if dir == "" {
		return nil
	}
	f, err := os.CreateTemp(dir, ".echo-face-style-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(string(style))
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "echo-face-style"))
}

func styleFrames(style faceStyle) (awake, closed string, a, b []byte) {
	switch style {
	case pixelatedStyle:
		return "pixelated_awake", "pixelated_dozing", pixelatedAwake, pixelatedDozing
	case smoothStyle:
		return "smooth_awake", "smooth_dozing", smoothAwake, smoothDozing
	default:
		return faceImageName, faceEyesClosedName, faceBackgroundPNG, faceEyesClosedPNG
	}
}

func ensureStyleImages(ctx context.Context, runtime FaceRuntime, loaded map[faceStyle]bool, style faceStyle) error {
	if loaded[style] {
		return nil
	}
	awake, closed, a, b := styleFrames(style)
	if err := putImage(ctx, runtime, awake, a); err != nil {
		return err
	}
	if err := putImage(ctx, runtime, closed, b); err != nil {
		return err
	}
	loaded[style] = true
	return nil
}

func pickerSlots(state faceState) []addonapi.Slot {
	if !state.picking {
		x, w := .79, .19
		if state.style == pixelatedStyle || state.style == smoothStyle {
			x, w = .815, .165
		}
		return []addonapi.Slot{addonapi.CanvasSlot("face_picker", x, .03, w, .11, addonapi.Button("face_picker", "Face", ""))}
	}
	result := make([]addonapi.Slot, 0, 4)
	for i, choice := range []struct{ id, label string }{{"face_original", "Original"}, {"face_pixelated", "Pixelated"}, {"face_smooth", "Smooth"}, {"face_cancel", "Cancel"}} {
		result = append(result, addonapi.CanvasSlot(choice.id, .0625+float64(i)*.225, .78, .20, .12, addonapi.Button(choice.id, choice.label, "")))
	}
	return result
}
