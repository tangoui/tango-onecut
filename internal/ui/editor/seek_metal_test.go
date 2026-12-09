//go:build darwin && cgo && yijian_metal_test

package editor

import "github.com/tangoui/tango/ui"

func init() {
	newDrawDriver = func(page func(*ui.Context), options ui.DriverOptions) (*ui.Driver, func() error, func(), string, error) {
		d, wait, close, err := ui.YijianMetalDriver(page, options)
		return d, wait, close, "metal-ui", err
	}
}
