# Contributing to HexShell / 参与贡献

Thanks for your interest in contributing to **HexShell**! Both Chinese and English issues/PRs are welcome.

感谢关注并参与 **HexShell** 开发！欢迎使用中文或英文提交 Issue 与 Pull Request。

---

## Development Setup / 开发环境

- **OS**: macOS 13+
- **Go**: 1.26+ (`go.mod`)
- **Node.js**: 20+ (LTS 22 recommended)
- **Wails CLI**: install the version matching `go.mod`:

```bash
WAILS_VERSION="$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v2)"
go install "github.com/wailsapp/wails/v2/cmd/wails@${WAILS_VERSION}"
```

Run hot-reload development mode:

```bash
./build.sh dev
```

---

## Testing & Verification / 本地校验

Before opening a Pull Request, please run all checks below:

```bash
# 1. Frontend typecheck, production bundle & unit tests
cd frontend
npm ci
npm run build
node --test tests/*.test.mjs
cd ..

# 2. Go race-detector tests (skip interactive Keychain prompt on headless shells)
HEXSHELL_SKIP_KEYCHAIN_TEST=1 ./build.sh test

# 3. Verify macOS .app packaging
./build.sh build
```

---

## Guidelines / 提交规范

- **Conventional Commits**: Prefer clear prefixes such as `feat(sftp): ...`, `fix(ssh): ...`, `refactor(ui): ...`, `docs(readme): ...`, `ci(github): ...`.
- **No Secrets or Real Hosts**: Never commit real server IPs, usernames, credentials, Keychain dumps, or private keys. Use RFC 5737 test addresses (`192.0.2.x`) for fixtures and screenshots.
- **Keep PRs Focused**: Split unrelated refactors, feature additions, and doc updates into separate commits or PRs when practical.
- **Security Issues**: Please report credential-handling, host-key verification, or command-injection vulnerabilities privately via GitHub Security Advisories instead of public issues.

---

## License

By contributing, you agree that your contributions will be licensed under the [Apache License 2.0](LICENSE).
