//go:build !cgo

package main

import (
	"errors"
)

func RunSDLBrowser(_ string, _ *RuntimeConfig, _ *BinaryCache) error {
	return errors.New("GUI mode requires a cgo build with SDL2 and OpenGL (rebuild with CGO_ENABLED=1)")
}

func RenderOffscreen3DShot(_ *TabVM, _ VMStats, _ string, _ bool) error {
	return errors.New("offscreen OpenGL capture requires a cgo build with SDL2 and OpenGL")
}

func RenderOffscreenVoidworksSequence(_ *TabVM, _ string) error {
	return errors.New("offscreen OpenGL capture requires a cgo build with SDL2 and OpenGL")
}
