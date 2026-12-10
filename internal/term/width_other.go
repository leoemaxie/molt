//go:build !windows && !linux && !darwin && !freebsd

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package term

import "os"

// terminalWidth is unknown here; Width falls back to COLUMNS and then 80.
func terminalWidth(*os.File) int { return 0 }
