package modbus

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestRTUOverUDPTransporterTimeout(t *testing.T) {
	// A UDP server that reads requests but never answers.
	ln, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	handler := NewRTUOverUDPClientHandler(ln.LocalAddr().String())
	handler.Timeout = 100 * time.Millisecond
	defer handler.Close()

	client := NewClient(handler)

	done := make(chan error, 1)
	go func() {
		_, err := client.ReadHoldingRegisters(context.Background(), 0, 1)
		done <- err
	}()

	select {
	case err := <-done:
		var netErr net.Error
		if !errors.As(err, &netErr) || !netErr.Timeout() {
			t.Fatalf("expected timeout error, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("request did not time out")
	}

	if handler.conn != nil {
		t.Fatal("expected connection to be closed after timeout")
	}
}

func TestRTUOverUDPTransporterDropsLateResponse(t *testing.T) {
	ln, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	// Answer the first request too late, answer the second one in time.
	go func() {
		buf := make([]byte, rtuMaxSize)
		for i := 0; ; i++ {
			n, addr, err := ln.ReadFrom(buf)
			if err != nil {
				return
			}
			req := buf[:n]
			// slave id, function 0x03, byte count 2, value, crc
			value := []byte{0x00, byte(i + 1)}
			resp := []byte{req[0], req[1], 0x02}
			resp = append(resp, value...)
			var crc crc
			crc.reset().pushBytes(resp)
			resp = append(resp, byte(crc.value()), byte(crc.value()>>8))
			if i == 0 {
				time.Sleep(200 * time.Millisecond)
			}
			_, _ = ln.WriteTo(resp, addr)
		}
	}()

	handler := NewRTUOverUDPClientHandler(ln.LocalAddr().String())
	handler.Timeout = 100 * time.Millisecond
	handler.SlaveID = 1
	defer handler.Close()
	client := NewClient(handler)

	if _, err := client.ReadHoldingRegisters(context.Background(), 0, 1); err == nil {
		t.Fatal("expected first request to time out")
	}
	// Let the late reply to the first request arrive.
	time.Sleep(200 * time.Millisecond)

	results, err := client.ReadHoldingRegisters(context.Background(), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if results[1] != 2 {
		t.Fatalf("got reply to the earlier request: % x", results)
	}
}
