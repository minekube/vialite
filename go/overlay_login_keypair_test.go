package vialite

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// overlayLoginPacketHandlerPath is the adapted upstream file that vialite ships
// in place of ViaProxy's own copy; it lives under the overlay root, not the
// vialite-native bridge directory, because its parent directory and package are
// upstream's.
const overlayLoginPacketHandlerPath = "../build/overlay/src/main/java/net/raphimc/viaproxy/proxy/packethandler/LoginPacketHandler.java"

// staticKeyPairDeclaration matches any static, final key pair that is generated
// in the class initializer — upstream's shape (`private static final KeyPair
// KEY_PAIR = CryptUtil.generateKeyPair();`), whatever the field is called and
// however the line is wrapped or spaced. That initializer is exactly what the
// overlay must not reintroduce: in a native image it runs at build time, so the
// RSA generation (seconds of CPU, an entropy source, and a pair baked into the
// image) happens on the build machine and every artifact ships the same key.
var staticKeyPairDeclaration = regexp.MustCompile(`(?m)^\s*(?:private|protected|public)?\s*static\s+final\s+KeyPair\s+\w+\s*=\s*CryptUtil\.generateKeyPair\s*\(`)

// TestOverlayCreatesLegacyLoginKeyPairLazily guards the overlay delta that keeps
// the pre-26.4 login key pair out of the native image's build-time state.
//
// LoginPacketHandler.java is upstream's file shipped in adapted form (see
// build/overlay/README.md, "Intentional deltas from upstream"), and its only
// delta is that the *legacy* key pair is created on first use instead of in a
// `static final` initializer. Upstream generates it eagerly, as
// `private static final KeyPair KEY_PAIR = CryptUtil.generateKeyPair();`. A
// GraalVM native image runs class initializers at build time, so that form makes
// the image build generate an RSA key pair before main and bake the result into
// every artifact built from that commit — a slow, entropy-hungry build step and
// one key pair shared by every deployment instead of one per native image.
//
// A ViaProxy pin bump re-copies upstream files and drops overlay deltas silently
// (build/overlay/README.md); that is why every other delta in this directory has
// a contract test here. This one had none: a bump that restored upstream's
// LoginPacketHandler.java verbatim would bring the eager key generation back and
// nothing in CI would say so. Since upstream 3.5.0 the same file also carries
// the 26.4 login rework (the per-connection SessionKeys26_4 key exchange and the
// C2SLoginOptionsAppliedPacket / S2CLoginApplyOptionsPacket exchange), which the
// overlay keeps verbatim — a re-derivation that "fixes" the key pair by hand
// could silently drop that instead, so both directions are pinned here.
//
// The behavioural proof — a classic 26.4+ client and a classic pre-26.4
// (encryption-handshake) client both joining a real backend through
// Gate classic -> vialite -> Paper, plus the native image starting without a
// build-time key generation step — lives in the pod harness, not in CI. This Go
// test is the contract guard, because CI cannot build or start the native image
// in this job.
func TestOverlayCreatesLegacyLoginKeyPairLazily(t *testing.T) {
	content, err := os.ReadFile(overlayLoginPacketHandlerPath)
	if err != nil {
		t.Fatalf("read %s: %v", overlayLoginPacketHandlerPath, err)
	}
	handler := string(content)

	// The delta itself: a lazily created, volatile legacy pair behind a
	// double-checked initializer.
	if !strings.Contains(handler, "private static volatile KeyPair legacyKeyPair;") {
		t.Error("LoginPacketHandler.java no longer declares the legacy login key pair as a lazily assigned volatile static (private static volatile KeyPair legacyKeyPair;)")
	}
	if !strings.Contains(handler, "private static KeyPair legacyKeyPair()") {
		t.Error("LoginPacketHandler.java no longer creates the legacy login key pair through legacyKeyPair()")
	}
	if !strings.Contains(handler, "synchronized (LoginPacketHandler.class)") {
		t.Error("legacyKeyPair() no longer guards the first creation with a lock, so two concurrent joins can race and one client would be encrypted against a different pair")
	}
	if strings.Count(handler, "CryptUtil.generateKeyPair()") != 1 {
		t.Errorf("LoginPacketHandler.java must generate the legacy key pair in exactly one place (the lazy initializer), found %d call(s) to CryptUtil.generateKeyPair()",
			strings.Count(handler, "CryptUtil.generateKeyPair()"))
	}
	if !strings.Contains(handler, "legacyKeyPair = current;") {
		t.Error("legacyKeyPair() no longer stores the pair it generated, so every legacy join would generate a fresh RSA key pair")
	}

	// Every use of the legacy pair must go through the accessor: one leftover
	// KEY_PAIR reference next to a lazy field would not compile, and one leftover
	// eager field would defeat the delta.
	if strings.Contains(handler, "KEY_PAIR") {
		t.Error("LoginPacketHandler.java still references upstream's KEY_PAIR field; the overlay must route every legacy use through legacyKeyPair()")
	}
	if staticKeyPairDeclaration.MatchString(handler) {
		t.Error("LoginPacketHandler.java declares a static final KeyPair initialised with CryptUtil.generateKeyPair(): a native image would generate the legacy RSA key pair at build time and bake it into the artifact (build/overlay/README.md, \"Intentional deltas from upstream\")")
	}
	if strings.Contains(handler, "private static final KeyPair KEY_PAIR = CryptUtil.generateKeyPair()") {
		t.Error("LoginPacketHandler.java carries upstream's `private static final KeyPair KEY_PAIR = CryptUtil.generateKeyPair()` verbatim: the overlay delta was lost and the native image will generate a key pair at build time")
	}

	// The 26.4 login rework must stay verbatim, so a future bump cannot be
	// "re-derived" by dropping upstream's newest login path.
	for _, want := range []string{
		"import com.viaversion.viaversion.protocols.v26_3to26_4.crypto.SessionKeys26_4;",
		"SessionKeys26_4.createKeyPair()",
		"SessionKeys26_4.createSalt()",
		"SessionKeys26_4.DEFAULT_SERVER_NAME",
		"SessionKeys26_4.decodePublicKey(",
		"sessionKeys.authenticationDigest()",
		"com.viaversion.viaversion.protocols.v26_3to26_4.provider.ConnectionOptionsProvider",
		"new S2CLoginApplyOptionsPacket(ConnectionOptionsProvider.ENCRYPTION)",
		"packet instanceof C2SLoginOptionsAppliedPacket",
		"packet instanceof S2CLoginApplyOptionsPacket",
		"new C2SLoginOptionsAppliedPacket()",
	} {
		if !strings.Contains(handler, want) {
			t.Errorf("LoginPacketHandler.java no longer carries upstream's 26.4 login path (%q missing): the overlay must keep that rework verbatim and change only the legacy key pair", want)
		}
	}
}
