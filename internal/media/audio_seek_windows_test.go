//go:build windows

package media

import (
	"testing"
	"time"
)

func TestAudioTrimAfterSeek(t *testing.T) {
	// 1. 整包 preroll 都在 seekTarget 之前 -> 丢弃并继续读下一包。
	skip, dropAll, off, done := audioTrimAfterSeek(38*time.Second, 500*time.Millisecond, 40*time.Second, 48000)
	if !dropAll || done || skip != 0 || off != 0 {
		t.Fatalf("preroll drop mismatch: skip=%d dropAll=%v off=%v done=%v", skip, dropAll, off, done)
	}

	// 2. 本包恰好跨过 seekTarget -> 精确裁剪到双声道对齐采样点，偏移为 0。
	// sampleStart=39.75s, sampleDur=1s, seekTarget=40s -> 跳过 0.25s = 12000 frames = 24000 float32 samples。
	skip, dropAll, off, done = audioTrimAfterSeek(39750*time.Millisecond, time.Second, 40*time.Second, 96000)
	if dropAll || !done || off != 0 {
		t.Fatalf("straddle flags mismatch: skip=%d dropAll=%v off=%v done=%v", skip, dropAll, off, done)
	}
	if skip%2 != 0 {
		t.Fatalf("skipSamples must be even (stereo), got %d", skip)
	}
	wantFrames := int(250 * time.Millisecond * sampleRate / time.Second)
	gotFrames := skip / 2
	if diff := gotFrames - wantFrames; diff < -sampleRate/1000 || diff > sampleRate/1000 {
		t.Fatalf("skipFrames=%d, want %d (±1ms)", gotFrames, wantFrames)
	}

	// 3. MF 跳晚了 (sampleStart > seekTarget) -> 不丢包，记录正偏移校准播放时钟。
	skip, dropAll, off, done = audioTrimAfterSeek(41200*time.Millisecond, time.Second, 40*time.Second, 96000)
	if dropAll || !done || skip != 0 || off != 1200*time.Millisecond {
		t.Fatalf("late seek offset mismatch: skip=%d dropAll=%v off=%v done=%v", skip, dropAll, off, done)
	}

	// 4. 超大早跳偏差 (>15s) -> 不死循环丢包，改为记录负偏移校准。
	skip, dropAll, off, done = audioTrimAfterSeek(20*time.Second, time.Second, 40*time.Second, 96000)
	if dropAll || !done || skip != 0 || off != -20*time.Second {
		t.Fatalf("huge early seek mismatch: skip=%d dropAll=%v off=%v done=%v", skip, dropAll, off, done)
	}

	// 5. 无时间戳 (sampleStart == 0 且差距 > 15s) -> 不误清零，返回 offset=0。
	skip, dropAll, off, done = audioTrimAfterSeek(0, time.Second, 40*time.Second, 96000)
	if dropAll || !done || skip != 0 || off != 0 {
		t.Fatalf("zero ts mismatch: skip=%d dropAll=%v off=%v done=%v", skip, dropAll, off, done)
	}
}
