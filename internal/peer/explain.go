/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package peer

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strings"
)

// Explain turns a transfer error into a message the user can act on.
func Explain(err error) string {
	var verify *tls.CertificateVerificationError
	switch {
	case errors.Is(err, ErrWrongCode):
		return "The code was not accepted. Check it on the old computer and try again."
	case errors.Is(err, context.DeadlineExceeded):
		return "The old computer did not answer in time. Check that both computers are on the same network and that Molt is still sharing."
	case errors.As(err, &verify) || strings.Contains(err.Error(), "pairing") || strings.Contains(err.Error(), "fingerprint"):
		return "This is not the computer the code belongs to. Check the address and the code on the old computer."
	}

	var ne net.Error
	if errors.As(err, &ne) || strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), "no route") {
		return "Could not reach the old computer. Check that both are on the same Wi-Fi or cable network, that Molt is sharing, and that the firewall allows it. Windows may ask on the old computer the first time: choose Private networks and Allow. Some guest or public networks keep devices apart; use a home network or a phone hotspot."
	}

	return "The transfer failed: " + err.Error()
}
