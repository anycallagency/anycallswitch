package agi

import "context"

// pickCallerID may replace the outgoing caller ID (random caller-ID pools). Owned by the security module.
//
// Two things replace it, in this order:
//  1. a security list whose action is random_tollfree / random_local / random_mixed matched the call:
//     a number from the global Random Caller ID Pool (numbers with no named pool) is presented instead;
//  2. the customer or plan presents from a named caller-ID pool: a random number from that pool.
//
// policy() has already refused the call when either source is empty, so an empty pick keeps cli.
func (e *Engine) pickCallerID(ctx context.Context, acc account, dst, cli string) string {
	p, err := e.loadSecPolicy(ctx, acc)
	if err != nil {
		return cli
	}
	if p.enabled {
		if hit := e.screenCall(ctx, acc, p, cli, dst); hit != nil {
			if typ, random := randomType(hit.action); random {
				if n := e.randomPoolNumber(ctx, typ); n != "" {
					return n
				}
			}
		}
	}
	if p.poolOn && p.poolID.Valid {
		if n := e.namedPoolNumber(ctx, p.poolID.Int64); n != "" {
			return n
		}
	}
	return cli
}
