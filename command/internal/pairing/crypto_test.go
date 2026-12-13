package pairing

import (
	"bytes"
	"testing"
)

func TestOPAQUEAuthenticatesPairingContext(t *testing.T) {
	const code = "RK7M4H2Q"
	offer, err := Register("command", "session", code)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, authority, session string
		tamper                   bool
	}{
		{"wrong command", "other", "session", false},
		{"wrong session", "command", "other", false},
		{"changed response", "command", "session", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, ke1, err := Start(tc.authority, tc.session, code)
			if err != nil {
				t.Fatal(err)
			}
			challenge, ke2, err := offer.Start(ke1)
			if err != nil {
				t.Fatal(err)
			}
			defer challenge.Clear()
			if tc.tamper {
				ke2[len(ke2)-1] ^= 1
			}
			if _, _, err := client.Finish(ke2); err == nil {
				t.Fatal("client accepted an unauthenticated response")
			}
		})
	}
	client, ke1, err := Start("command", "session", code)
	if err != nil {
		t.Fatal(err)
	}
	challenge, ke2, err := offer.Start(ke1)
	if err != nil {
		t.Fatal(err)
	}
	ke3, clientKey, err := client.Finish(ke2)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(clientKey)
	serverKey, err := challenge.Finish(ke3)
	defer clear(serverKey)
	if err != nil || !bytes.Equal(clientKey, serverKey) {
		t.Fatal("mutual key confirmation failed")
	}
	if _, err := challenge.Finish(ke3); err == nil {
		t.Fatal("completed challenge accepted a replay")
	}
}

func TestEnrollmentPacketBindsRecipientGenerationAndDirection(t *testing.T) {
	key := bytes.Repeat([]byte{42}, 32)
	message := []byte("authorize")
	packet, err := Seal(key, "command", "session", "phone", "generation", Commit, message)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, authority, session, device, generation, label string
	}{
		{"wrong authority", "other", "session", "phone", "generation", Commit},
		{"wrong session", "command", "other", "phone", "generation", Commit},
		{"wrong phone", "command", "session", "other", "generation", Commit},
		{"wrong generation", "command", "session", "phone", "other", Commit},
		{"reflected receipt", "command", "session", "phone", "generation", Receipt},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Open(key, tc.authority, tc.session, tc.device, tc.generation, tc.label, packet); err == nil {
				t.Fatal("opened the packet in a different context")
			}
		})
	}
	plaintext, err := Open(key, "command", "session", "phone", "generation", Commit, packet)
	if err != nil || !bytes.Equal(plaintext, message) {
		t.Fatal("could not open the matching packet")
	}
	packet[len(packet)-1] ^= 1
	if _, err := Open(key, "command", "session", "phone", "generation", Commit, packet); err == nil {
		t.Fatal("opened a modified packet")
	}
}
