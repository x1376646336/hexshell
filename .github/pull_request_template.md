## Summary / 变更说明

<!-- Briefly describe what this PR changes and why. -->

## Related Issue / 关联 Issue

- Fixes #

## Verification / 自测验证

- [ ] `cd frontend && npm run build` (`vue-tsc --noEmit && vite build`) passes with no warnings
- [ ] `cd frontend && node --test tests/*.test.mjs` passes
- [ ] `HEXSHELL_SKIP_KEYCHAIN_TEST=1 ./build.sh test` (`go test -race ./...`) passes
- [ ] Verified no real hosts, credentials, private keys, or personal paths are committed
