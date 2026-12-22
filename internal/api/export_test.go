// SPDX-License-Identifier: Apache-2.0

package api

// NoRetryPause removes the pause between the attempts of a POST that still runs.
func NoRetryPause(c *Client) { c.retryStep = 0 }
