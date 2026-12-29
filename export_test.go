// SPDX-License-Identifier: Apache-2.0

package cv

import "net/http"

// SetTestTransport lets external tests observe when Refresh reads a response body.
func SetTestTransport(r *Reader, tr http.RoundTripper) {
	r.client.Transport = tr
}
