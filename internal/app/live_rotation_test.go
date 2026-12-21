package app

import (
	"testing"
)

// rotationStub is a minimal videoPlayer so a cell's rotation can be driven
// the way the app drives it: show() hands a player to the rotation before
// change() is called from the menu.
type rotationStub struct{}

func (rotationStub) Play()            {}
func (rotationStub) Pause()           {}
func (rotationStub) Playing() bool    { return false }
func (rotationStub) Close()           {}
func (rotationStub) Err() error       { return nil }
func (rotationStub) Size() (int, int) { return 1920, 1080 }

func showRotationForCell(cell *liveCell, p videoPlayer) {
	cell.surface.rotation = &cell.rotation
	cell.surface.rotation.show(rotationTarget{item: cell, part: cell.idx}, p)
}

// TestLiveCellRotationIndependent checks the fix for MyLive's missing picture
// rotation: each cell keeps its own orientation, and turning one cell must not
// turn the others. This is why liveCell carries a videoRotation of its own
// instead of sharing the app-wide one (which is a single-player model).
func TestLiveCellRotationIndependent(t *testing.T) {
	p := rotationStub{}
	c1 := newLiveCell(0)
	c2 := newLiveCell(1)
	showRotationForCell(c1, p)
	showRotationForCell(c2, p)

	c1.rotation.change(func(o *orientation) { o.turn(1) }) // 90°
	c2.rotation.change(func(o *orientation) { o.turn(2) }) // 180°

	if got := c1.rotation.turns * 90; got != 90 {
		t.Fatalf("cell 1 rotation = %d°, want 90°", got)
	}
	if got := c2.rotation.turns * 90; got != 180 {
		t.Fatalf("cell 2 rotation = %d°, want 180°", got)
	}

	// Turning cell 1 again leaves cell 2 untouched.
	c1.rotation.change(func(o *orientation) { o.turn(1) })
	if got := c1.rotation.turns * 90; got != 180 {
		t.Fatalf("cell 1 rotation after another turn = %d°, want 180°", got)
	}
	if got := c2.rotation.turns * 90; got != 180 {
		t.Fatalf("cell 2 rotation changed to %d°, want it to stay 180°", got)
	}

	// A cell's rotation reaches its own surface, not the app-wide rotation.
	if c1.surface.rotation != &c1.rotation || c2.surface.rotation != &c2.rotation {
		t.Fatal("each cell's surface must carry that cell's own rotation")
	}
}

func TestLiveCellRotationMirrorAndReset(t *testing.T) {
	cell := newLiveCell(0)
	showRotationForCell(cell, rotationStub{})
	cell.rotation.change(func(o *orientation) { o.turn(1) })
	cell.rotation.change(func(o *orientation) { o.mirror(true) })
	// Mirroring follows the screen (video_rotation.go:30): at 90° a horizontal
	// mirror flips the picture's vertical axis, so the native layer sees
	// (turns+2)%4 with the mirror bit inverted.
	turns, mirrored := cell.rotation.layer()
	if turns != 3 || !mirrored {
		t.Fatalf("layer = (%d, %v), want (3, true)", turns, mirrored)
	}
	cell.rotation.change(func(o *orientation) { o.reset() })
	if turns, mirrored := cell.rotation.layer(); turns != 0 || mirrored {
		t.Fatalf("layer after reset = (%d, %v), want (0, false)", turns, mirrored)
	}
}

// TestLiveCellRotationResetContract pins show()'s contract as the cell uses
// it: a new target resets the orientation unless keep is set, while merely
// re-showing the same target keeps it. This is what makes a rotated cell stay
// rotated while it keeps playing, and go upright when the slot is reused.
func TestLiveCellRotationResetContract(t *testing.T) {
	cell := newLiveCell(0)
	p := rotationStub{}
	showRotationForCell(cell, p)
	cell.rotation.change(func(o *orientation) { o.turn(1) })

	// Same target again: orientation survives.
	showRotationForCell(cell, p)
	if cell.rotation.turns != 1 {
		t.Fatalf("rotation after re-show = %d, want 1", cell.rotation.turns)
	}

	// A different target resets unless keep is set.
	cell.surface.rotation.show(rotationTarget{item: cell, part: 99}, p)
	if cell.rotation.turns != 0 {
		t.Fatalf("rotation after new target = %d, want 0", cell.rotation.turns)
	}

	cell.rotation.change(func(o *orientation) { o.turn(2) })
	cell.rotation.keep = true
	cell.surface.rotation.show(rotationTarget{item: cell, part: 100}, p)
	if cell.rotation.turns != 2 {
		t.Fatalf("rotation with keep after new target = %d, want 2", cell.rotation.turns)
	}
}
