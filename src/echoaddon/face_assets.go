package echoaddon

import _ "embed"

const (
	faceImageName      = "face_bg"
	faceEyesClosedName = "face_eyes_closed"
)

// faceBackgroundPNG is the open-eye Show 5 background: two cyan eyes on the ECHO dark ground.
//
//go:embed echo-face-bg.png
var faceBackgroundPNG []byte

// faceEyesClosedPNG is the matching brief closed-eye frame.
//
//go:embed echo-face-eyes-closed.png
var faceEyesClosedPNG []byte
