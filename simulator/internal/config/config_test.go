package config

import "testing"

func TestClampToMax(t *testing.T) {
	t.Setenv("TOPIC_NAMESPACE", "ns")
	t.Setenv("SIM_DEVICE_COUNT", "50")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.DeviceCount != 5 || !c.Clamped {
		t.Fatalf("got %d clamped=%v", c.DeviceCount, c.Clamped)
	}
}

func TestNamespaceRequired(t *testing.T) {
	t.Setenv("TOPIC_NAMESPACE", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected error")
	}
}
