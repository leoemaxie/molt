/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package gui

import "context"

// localShares maps share names to where this machine's plugins keep them,
// for pulls from a computer with another operating system.
func (s *Server) localShares(ctx context.Context) map[string]string {
	eng, err := s.cfg.Factory(ctx, "")
	if err != nil {
		return nil
	}

	return eng.LocalShares(ctx)
}
