package topology

import "testing"

func TestEdgeTransitions(t *testing.T) {
	topo := New(20)
	topo.UpsertScreen(Screen{
		DeviceID: "linux-host", DeviceName: "Linux", Width: 1920, Height: 1080, X: 0, Y: 0, Online: true, IsLocal: true,
	})
	topo.UpsertScreen(Screen{
		DeviceID: "win-client", DeviceName: "Windows", Width: 2560, Height: 1440, Online: true,
	})

	// Auto-placed to the right of Linux (X=1920, Y=0)
	tr, ok := topo.CheckEdgeTransition("linux-host", 1919, 540)
	if !ok {
		t.Fatalf("expected right-edge transition from linux-host to win-client")
	}
	if tr.ToID != "win-client" || tr.Edge != EdgeRight || tr.TargetX != 1 || tr.TargetY != 540 {
		t.Fatalf("unexpected transition: %+v", tr)
	}

	// Corner deadzone should suppress transition at y=5
	if _, ok := topo.CheckEdgeTransition("linux-host", 1919, 5); ok {
		t.Fatalf("expected corner deadzone to suppress transition")
	}

	// Returning left from Windows to Linux
	back, ok := topo.CheckEdgeTransition("win-client", 0, 540)
	if !ok || back.ToID != "linux-host" || back.Edge != EdgeLeft || back.TargetX != 1918 {
		t.Fatalf("unexpected return transition: ok=%v %+v", ok, back)
	}

	// Re-arrange Windows above Linux
	topo.PlaceRelative("win-client", "linux-host", EdgeTop)
	up, ok := topo.CheckEdgeTransition("linux-host", 960, 0)
	if !ok || up.ToID != "win-client" || up.Edge != EdgeTop {
		t.Fatalf("expected top transition after PlaceRelative(EdgeTop), got ok=%v %+v", ok, up)
	}
}
