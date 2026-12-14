package security

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash"
)

const (
	identityV2Marker = 0x00
	identityV3Marker = 0x01

	prfHMACSHA1   uint32 = 0
	prfHMACSHA256 uint32 = 1
	prfHMACSHA512 uint32 = 2

	defaultIterations = 100000
	defaultSaltSize   = 16
	defaultSubkeySize = 32
)

// HashPassword produces an ASP.NET Core Identity v3 compatible password hash
// (PBKDF2-HMAC-SHA512, 100,000 iterations, 16-byte salt, 32-byte subkey).
func HashPassword(password string) (string, error) {
	salt := make([]byte, defaultSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}

	subkey, err := pbkdf2.Key(sha512.New, password, salt, defaultIterations, defaultSubkeySize)
	if err != nil {
		return "", err
	}

	out := make([]byte, 13+len(salt)+len(subkey))
	out[0] = identityV3Marker
	binary.BigEndian.PutUint32(out[1:5], prfHMACSHA512)
	binary.BigEndian.PutUint32(out[5:9], defaultIterations)
	binary.BigEndian.PutUint32(out[9:13], uint32(len(salt)))
	copy(out[13:13+len(salt)], salt)
	copy(out[13+len(salt):], subkey)

	return base64.StdEncoding.EncodeToString(out), nil
}

// VerifyPassword verifies a password against an ASP.NET Core Identity v2 or v3 hash.
// Returns (matched, needsRehash).
func VerifyPassword(hashedPassword, providedPassword string) (bool, bool) {
	if hashedPassword == "" {
		return false, false
	}

	decoded, err := base64.StdEncoding.DecodeString(hashedPassword)
	if err != nil || len(decoded) == 0 {
		return false, false
	}

	switch decoded[0] {
	case identityV2Marker:
		ok := verifyIdentityV2(decoded, providedPassword)
		return ok, ok // v2 hashes should be upgraded to v3 on login
	case identityV3Marker:
		ok, iter, prf := verifyIdentityV3(decoded, providedPassword)
		needsRehash := ok && (iter < defaultIterations || prf != prfHMACSHA512)
		return ok, needsRehash
	default:
		return false, false
	}
}

func verifyIdentityV2(decoded []byte, password string) bool {
	// Format: [0x00][16-byte salt][32-byte subkey] = 49 bytes, PBKDF2-HMAC-SHA1, 1000 iterations
	if len(decoded) != 1+16+32 {
		return false
	}
	salt := decoded[1:17]
	expectedSubkey := decoded[17:49]

	actualSubkey, err := pbkdf2.Key(sha1.New, password, salt, 1000, 32)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(actualSubkey, expectedSubkey) == 1
}

func verifyIdentityV3(decoded []byte, password string) (bool, uint32, uint32) {
	if len(decoded) < 13 {
		return false, 0, 0
	}
	prf := binary.BigEndian.Uint32(decoded[1:5])
	iterCount := binary.BigEndian.Uint32(decoded[5:9])
	saltLength := binary.BigEndian.Uint32(decoded[9:13])

	if saltLength < 16 || iterCount == 0 || iterCount > 10_000_000 {
		return false, 0, 0
	}
	if uint64(13)+uint64(saltLength) >= uint64(len(decoded)) {
		return false, 0, 0
	}

	salt := decoded[13 : 13+saltLength]
	expectedSubkey := decoded[13+saltLength:]
	if len(expectedSubkey) < 16 {
		return false, 0, 0
	}

	hashFn, err := prfHash(prf)
	if err != nil {
		return false, 0, 0
	}

	actualSubkey, err := pbkdf2.Key(hashFn, password, salt, int(iterCount), len(expectedSubkey))
	if err != nil {
		return false, 0, 0
	}

	return subtle.ConstantTimeCompare(actualSubkey, expectedSubkey) == 1, iterCount, prf
}

func prfHash(prf uint32) (func() hash.Hash, error) {
	switch prf {
	case prfHMACSHA1:
		return sha1.New, nil
	case prfHMACSHA256:
		return sha256.New, nil
	case prfHMACSHA512:
		return sha512.New, nil
	default:
		return nil, errors.New("unsupported pbkdf2 prf")
	}
}
