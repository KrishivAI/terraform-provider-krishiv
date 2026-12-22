// SPDX-License-Identifier: Apache-2.0

package api

import "time"

// NoRetryPause removes the pause between the attempts of a POST that still runs.
func NoRetryPause(c *Client) { c.retryStep = 0 }

// RetryFor limits how long a POST that still runs is asked again.
func RetryFor(c *Client, d time.Duration) { c.retryFor = d }
