package voice

import "net/url"

// IdentityKey says whose account someone on a Voice server has. Two are the
// same Voice identity only if they are equal: a UID alone isn't enough, as
// another Voice platform or installation may give the same one to somebody
// else. PlatformID.IdentityKey makes one.
type IdentityKey struct {
	Platform PlatformID
	// Installation is the normalised address of the installation the UID is
	// from; "" on a platform without Properties.Installations.
	Installation string
	// UID is the account's, such as a TeamSpeak UID or a Fluxer user ID.
	UID string
}

// IdentityKey returns the key of whoever has uid on the platform's Voice
// server at address. It is invalid if one of them is missing.
func (p PlatformID) IdentityKey(address, uid string) IdentityKey {
	k := IdentityKey{Platform: p, UID: uid}
	if p.Properties().Installations {
		k.Installation = p.NormaliseAddress(address)
	}
	return k
}

// Valid reports whether k names an account that can be linked. An invalid key
// must match nobody.
func (k IdentityKey) Valid() bool {
	p := k.Platform.Properties()
	if !p.VoiceIdentities || k.UID == "" {
		return false
	}
	if !p.Installations {
		return k.Installation == ""
	}
	u, err := url.Parse(k.Installation)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" &&
		k.Installation == u.Scheme+"://"+u.Host && k.Installation == k.Platform.NormaliseAddress(k.Installation)
}
