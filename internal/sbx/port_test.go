package sbx

import (
	"context"
	"testing"
)

func TestListPortsArray(t *testing.T) {
	logPath := newStubSbx(t, `[{"host_ip":"127.0.0.1","host_port":3000,"sandbox_port":8080,"protocol":"tcp4"}]`)
	ports, err := New("/nonexistent.sock").ListPorts(context.Background(), "box")
	if err != nil {
		t.Fatalf("ListPorts: %v", err)
	}
	if len(ports) != 1 || ports[0].HostPort != 3000 || ports[0].SandboxPort != 8080 || ports[0].Protocol != "tcp4" {
		t.Fatalf("unexpected ports: %+v", ports)
	}
	calls := stubCalls(t, logPath)
	if len(calls) != 1 || calls[0] != "port ls --json -- box" {
		t.Fatalf("unexpected calls: %v", calls)
	}
}

func TestListPortsWrappedObject(t *testing.T) {
	newStubSbx(t, `{"ports":[{"host_port":9090,"sandbox_port":9090,"protocol":"udp4"}]}`)
	ports, err := New("/nonexistent.sock").ListPorts(context.Background(), "box")
	if err != nil {
		t.Fatalf("ListPorts: %v", err)
	}
	if len(ports) != 1 || ports[0].HostPort != 9090 || ports[0].Protocol != "udp4" {
		t.Fatalf("unexpected ports: %+v", ports)
	}
}

func TestPublishAndUnpublishPorts(t *testing.T) {
	logPath := newStubSbx(t, "")
	client := New("/nonexistent.sock")

	if err := client.PublishPorts(context.Background(), "box", "3000:8080", "9090/udp"); err != nil {
		t.Fatalf("PublishPorts: %v", err)
	}
	if err := client.UnpublishPorts(context.Background(), "box", "3000:8080"); err != nil {
		t.Fatalf("UnpublishPorts: %v", err)
	}

	calls := stubCalls(t, logPath)
	want := []string{
		"port publish -- box 3000:8080 9090/udp",
		"port unpublish -- box 3000:8080",
	}
	if len(calls) != len(want) {
		t.Fatalf("expected %d calls, got %v", len(want), calls)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("call %d: want %q, got %q", i, want[i], calls[i])
		}
	}
}

func TestPortValidationErrors(t *testing.T) {
	client := New("/nonexistent.sock")
	if _, err := client.ListPorts(context.Background(), ""); err == nil {
		t.Fatal("expected error for empty sandbox name")
	}
	if err := client.PublishPorts(context.Background(), "box"); err == nil {
		t.Fatal("expected error for empty port specs")
	}
	if err := client.UnpublishPorts(context.Background(), "box", "   "); err == nil {
		t.Fatal("expected error for blank port specs")
	}
}
