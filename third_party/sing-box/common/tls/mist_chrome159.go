//go:build with_utls

package tls

import (
	"encoding/hex"
	mrand "math/rand/v2"

	utls "github.com/metacubex/utls"
)

// chrome159ExtraExt is the payload of Chrome 159's extension 0xca34, captured
// from a real Google Chrome 159 ClientHello. It is deterministic for a given
// Chrome build.
var chrome159ExtraExt, _ = hex.DecodeString("00b80582df1302010582df1302060582df13020d0582df13020e0582df13020f0582df1302120582df1302130582df13021408839a648c9b2d010708839a648c9b2d010808839a648c9b2d010908839a648c9b2d010a08839a648c9b2d010b08839a648c9b2d010c08839a648c9b2d010d08839a648c9b2d011208839a648c9b2d011304d679090104d679090404d679090504d679090604d679090704d679090804d679090a04d679090b04d679090c04d679090d04d679090f")

// MistChrome159Spec exposes the local Chrome 159 ClientHello template so the
// Mist app can reuse it for subscription fetches (local patch).
func MistChrome159Spec() *utls.ClientHelloSpec {
	return mistChrome159Spec()
}

// mistChrome159Spec builds a ClientHelloSpec that matches Chrome 159 as
// captured locally: same cipher suite list, MLKEM hybrid key share, ML-DSA
// signature schemes, ECH grease, ALPS and the extra 0xca34 extension.
func mistChrome159Spec() *utls.ClientHelloSpec {
	base, err := utls.UTLSIdToSpec(utls.HelloChrome_133)
	if err != nil {
		return nil
	}
	greases := []uint16{0x0a0a, 0x1a1a, 0x2a2a, 0x3a3a, 0x4a4a, 0x5a5a, 0x6a6a, 0x7a7a, 0x8a8a, 0x9a9a, 0xaaaa, 0xbaba, 0xcaca, 0xdada, 0xeaea, 0xfafa}
	grease := greases[mrand.IntN(len(greases))]

	exts := make([]utls.TLSExtension, 0, len(base.Extensions)+1)
	for _, ext := range base.Extensions {
		sig, ok := ext.(*utls.SignatureAlgorithmsExtension)
		if !ok {
			exts = append(exts, ext)
			continue
		}
		sig.SupportedSignatureAlgorithms = []utls.SignatureScheme{
			utls.SignatureScheme(grease),
			utls.SignatureScheme(0x0904), // ML-DSA-44
			utls.SignatureScheme(0x0905), // ML-DSA-65
			utls.SignatureScheme(0x0906), // ML-DSA-87
			utls.ECDSAWithP256AndSHA256,
			utls.PSSWithSHA256,
			utls.PKCS1WithSHA256,
			utls.ECDSAWithP384AndSHA384,
			utls.PSSWithSHA384,
			utls.PKCS1WithSHA384,
			utls.PSSWithSHA512,
			utls.PKCS1WithSHA512,
		}
		exts = append(exts, sig)
	}
	exts = append(exts, &utls.GenericExtension{Id: 0xca34, Data: chrome159ExtraExt})
	base.Extensions = utls.ShuffleChromeTLSExtensions(exts)
	return &base
}
