# A held order: a per-order limit below the price

- `input.json`: the `external-check-input/v0` document capsulectl's `deal check` wrote to its rules
  checker's stdin for a payment of 2,000. Synthetic demo data from a throwaway profile.
- `limits.json`: the `policy-profile/v0` file that run's `--limits` named, a per-order limit of 1,000.
- `result.json`: what `guard check` printed for them when built from this repository at
  `7aaccad`, before its evaluation moved into this package.

The run left the 7-day period unchecked (`--unchecked-caps window`).

Recorded 2026-12-07 from the end-to-end test
`test_a_spending_limit_holds_an_order_before_the_seller_hears_of_it`
(`demo/ard/tests/test_e2e.py`, evidencebook-skills `a877bda`), changed in one place to set the
per-order limit alone (`limits.seal(..., period="per_order")`), with `capsulectl-deal` built from
evidencebook `b6fdd59`. A script standing as the checker saved its stdin, the limits file and the
output of the real binary.
