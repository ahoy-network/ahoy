package main

import (
	"slices"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
)

func codes(items ...whatsmeow.QRChannelItem) <-chan whatsmeow.QRChannelItem {
	out := make(chan whatsmeow.QRChannelItem, len(items))
	for _, x := range items {
		out <- x
	}
	close(out)
	return out
}

func code(text string) whatsmeow.QRChannelItem {
	return whatsmeow.QRChannelItem{Event: whatsmeow.QRChannelEventCode, Code: text, Timeout: 20 * time.Second}
}

func TestEachCodeIsShownWhileSomeoneLooks(t *testing.T) {
	w := newWorld(t, "")
	w.ahoy.looking = 2
	w.b.problem = "The phone or WhatsApp closed the session."
	linked, err := w.b.offer(t.Context(), codes(code("1"), code("2"), whatsmeow.QRChannelSuccess))
	if err != nil || !linked || w.b.problem != "" {
		t.Fatalf("got %v %v %q", linked, err, w.b.problem)
	}
	want := []pairing{{State: "code", Code: "1", Seconds: 20, How: howToScan}, {State: "code", Code: "2", Seconds: 20, How: howToScan}}
	if !slices.Equal(w.ahoy.paired, want) {
		t.Fatalf("got %+v", w.ahoy.paired)
	}

	w.ahoy.looking = 1
	w.ahoy.paired = nil
	if linked, err = w.b.offer(t.Context(), codes(code("1"), code("2"), code("3"))); err != nil || linked || len(w.ahoy.paired) != 2 {
		t.Fatalf("nobody looks: %v %v %+v", linked, err, w.ahoy.paired)
	}
}

func TestWhyAPhoneIsNotLinked(t *testing.T) {
	for _, x := range []struct {
		item whatsmeow.QRChannelItem
		says bool
	}{{whatsmeow.QRChannelTimeout, false}, {whatsmeow.QRChannelScannedWithoutMultidevice, true}, {whatsmeow.QRChannelErrUnexpectedEvent, true}} {
		w := newWorld(t, "")
		if linked, err := w.b.offer(t.Context(), codes(x.item)); err != nil || linked || (w.b.problem != "") != x.says {
			t.Errorf("%s: %v %v %q", x.item.Event, linked, err, w.b.problem)
		}
	}
}
