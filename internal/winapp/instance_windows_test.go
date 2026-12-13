//go:build windows

package winapp

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "--post-taskbar-created" {
		os.Exit(probePostTaskbarCreated(os.Args[2]))
	}
	os.Exit(m.Run())
}

func uniqueIdentity(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), ExecutableName)
}

func TestTokenFacts(t *testing.T) {
	sid, err := UserSID()
	if err != nil || len(sid) < 8 || sid[:4] != "S-1-" {
		t.Fatalf("user SID: %q %v", sid, err)
	}
	exe, _ := os.Executable()
	if !SamePath(Identity(), exe) {
		t.Errorf("a process outside a protected copy is its own installation: %s %s", Identity(), exe)
	}
	t.Logf("elevated=%v sid=%s", IsElevated(), sid)
}

func TestInstanceLock(t *testing.T) {
	identity := uniqueIdentity(t)
	first, ok, err := Acquire(identity, false)
	if err != nil || !ok {
		t.Fatalf("the first instance takes the lock: %v", err)
	}
	if _, ok, err := Acquire(identity, false); ok || err != nil {
		t.Errorf("a second instance of the same installation does not: %v %v", ok, err)
	}
	other, ok, err := Acquire(uniqueIdentity(t), false)
	if err != nil || !ok {
		t.Errorf("another installation has a lock of its own: %v", err)
	} else {
		other.Close()
	}
	if RestoreExisting(identity) {
		t.Error("nothing takes a restore request before the instance listens")
	}
	requests := make(chan struct{}, 2)
	if err := first.Listen(func() { requests <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	if !RestoreExisting(identity) {
		t.Fatal("the listening instance takes the restore request")
	}
	select {
	case <-requests:
	case <-time.After(5 * time.Second):
		t.Fatal("restore callback did not run")
	}
	first.Close()
	again, ok, err := Acquire(identity, false)
	if err != nil || !ok {
		t.Fatalf("a closed instance releases the lock: %v", err)
	}
	again.Close()
	if RestoreExisting(identity) {
		t.Error("a closed instance stops listening")
	}
}

// TestHandoffWaitsForTheLock 验证提权启动的新副本会等待发起提权的原进程释放单实例锁。
func TestHandoffWaitsForTheLock(t *testing.T) {
	identity := uniqueIdentity(t)
	parent, ok, err := Acquire(identity, false)
	if err != nil || !ok {
		t.Fatal(err)
	}
	type result struct {
		inst *Instance
		ok   bool
		err  error
		at   time.Time
	}
	child := make(chan result, 1)
	go func() {
		inst, ok, err := Acquire(identity, true)
		child <- result{inst, ok, err, time.Now()}
	}()
	time.Sleep(500 * time.Millisecond)
	released := time.Now()
	parent.Close()
	r := <-child
	if r.err != nil || !r.ok || r.at.Before(released) {
		t.Fatalf("the handoff waits for the parent and then takes the lock: %+v", r)
	}
	r.inst.Close()
}

func TestWithLock(t *testing.T) {
	name := fmt.Sprintf("PowerMeter.Test.%d", os.Getpid())
	called := false
	held, err := WithLock(name, 0, func() error {
		called = true
		inner := make(chan bool, 1)
		go func() {
			held, err := WithLock(name, 0, func() error { t.Error("second holder entered"); return nil })
			if err != nil {
				t.Error(err)
			}
			inner <- held
		}()
		if <-inner {
			t.Error("second holder acquired the lock")
		}
		return nil
	})
	if err != nil || !held || !called {
		t.Errorf("first holder: acquired=%v called=%v err=%v", held, called, err)
	}
}
