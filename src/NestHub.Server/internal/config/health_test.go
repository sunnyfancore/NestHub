package config

import "testing"

func TestHealthInterval(t *testing.T) {
	if Default().App.HealthCheckIntervalHours != 24 {
		t.Fatal("interval default")
	}
	t.Setenv("App__HealthCheckIntervalHours", "0")
	if Load().App.HealthCheckIntervalHours != 0 {
		t.Fatal("disable")
	}
	t.Setenv("App__HealthCheckIntervalHours", "8")
	if Load().App.HealthCheckIntervalHours != 8 {
		t.Fatal("override")
	}
}
