//go:build cgo

package editor

/*
#cgo LDFLAGS: -framework Foundation -framework AVFoundation
int yijian_microphone_status(void);
void yijian_request_microphone(void);
*/
import "C"

import (
	"context"

	"time"

	"onecut/internal/core/apptext"
)

func microphonePermission(ctx context.Context) error {
	status := C.yijian_microphone_status()
	if status < 0 {
		return apptext.Error("请从带麦克风用途说明的「OneCut.app」启动后录音")
	}
	if status == 0 {
		C.yijian_request_microphone()
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for status == 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
				status = C.yijian_microphone_status()
			}
		}
	}
	if status != 3 {
		return apptext.Error("未获得麦克风权限，请在系统设置的「隐私与安全性」中授权")
	}
	return ctx.Err()
}
