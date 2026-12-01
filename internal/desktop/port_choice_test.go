package desktop

import (
	"net"
	"os"
	"strings"
	"testing"
)

func TestAssignFreePortChangesStoppedPHP(t *testing.T) {
	a := testApp(t)
	_, inst := desktopHealthFixture(t, a, "php")
	next, err := a.AssignFreePort(inst.ID)
	if err != nil || next <= inst.Port {
		t.Fatalf("next=%d err=%v", next, err)
	}
	got, err := a.instanceByID(inst.ID)
	if err != nil || got.Port != next || got.State != "stopped" || got.PID != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestClosePortOccupantRefusesWhenTheProcessChanged(t *testing.T) {
	a := testApp(t)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	err = a.ClosePortOccupant(port, os.Getpid()+1)
	if err == nil || !strings.Contains(err.Error(), "已经变化") {
		t.Fatal(err)
	}
}
