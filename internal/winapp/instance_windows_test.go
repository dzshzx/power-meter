//go:build windows

package winapp

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestMain 允许测试将自身二进制作为第二个子进程启动，用于验证跨进程的单实例锁与
// 窗口恢复行为（见 probeInstance）。
func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "--instance-probe" {
		os.Exit(probeInstance(os.Args[2], os.Args[3]))
	}
	if len(os.Args) == 3 && os.Args[1] == "--post-taskbar-created" {
		os.Exit(probePostTaskbarCreated(os.Args[2]))
	}
	os.Exit(m.Run())
}

// probeInstance 尝试获取 identity 的单实例锁。首个实例在 dir 中写入 first.txt，
// 最多等待 1 分钟接收恢复请求，收到则退出码为 0（否则为 4）；后续实例向首个实例
// 发送恢复请求并写入 second.txt，请求被接收则退出码为 3（否则为 5）。两者均会记录
// 自身是否以管理员权限运行。
func probeInstance(identity, dir string) int {
	inst, ok, err := Acquire(identity, false)
	if err != nil {
		fmt.Println("acquire:", err)
		return 1
	}
	if !ok {
		restored := RestoreExisting(identity)
		_ = os.WriteFile(filepath.Join(dir, "second.txt"), fmt.Appendf(nil, "elevated=%v restored=%v", IsElevated(), restored), 0o644)
		if restored {
			return 3
		}
		return 5
	}
	defer inst.Close()
	requests := make(chan struct{}, 1)
	if err := inst.Listen(func() { requests <- struct{}{} }); err != nil {
		fmt.Println("listen:", err)
		return 1
	}
	_ = os.WriteFile(filepath.Join(dir, "first.txt"), fmt.Appendf(nil, "elevated=%v", IsElevated()), 0o644)
	select {
	case <-requests:
		_ = os.WriteFile(filepath.Join(dir, "restored.txt"), []byte("restored"), 0o644)
		return 0
	case <-time.After(time.Minute):
		return 4
	}
}

func uniqueIdentity(t *testing.T) string {
	t.Helper()
	var b [8]byte
	_, _ = rand.Read(b[:])
	return filepath.Join(t.TempDir(), "pm-instance-"+hex.EncodeToString(b[:]), ExecutableName)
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
		t.Fatal("the restore callback ran")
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
	name := "PowerMeter.Test." + filepath.Base(filepath.Dir(uniqueIdentity(t)))
	held, err := WithLock(name, time.Second, func() error {
		inner := make(chan bool, 1)
		go func() {
			held, _ := WithLock(name, 100*time.Millisecond, func() error { return nil })
			inner <- held
		}()
		if <-inner {
			t.Error("a second holder waits and gives up")
		}
		return nil
	})
	if err != nil || !held {
		t.Errorf("the first holder runs: %v %v", held, err)
	}
}
