# Third-party notices

QuotaVault for macOS is built on the work of others. This file lists the
projects it is derived from or depends on, with their license notices.

## QuotaDock

QuotaVault was inspired by, and reuses core provider and architecture ideas
from, **QuotaDock** by [jungdosa](https://github.com/jungdosa), licensed under
the MIT License. The original MIT copyright notice is reproduced in full below.

```
MIT License

Copyright (c) 2026 jungdosa

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Acknowledgements

- **Wails v3** (`github.com/wailsapp/wails/v3`) by Lea Anthony and
  contributors, MIT License. Provides the native macOS window, tray and
  webview bridge that QuotaVault's Go backend and React frontend talk through.
- **go-webauthn** (`github.com/go-webauthn/webauthn`) by the go-webauthn
  authors, BSD 3-Clause License. Implements the WebAuthn relying party used
  for Face ID / Touch ID passkey login to the mobile web app.
- **Tailscale** by Tailscale Inc. Not bundled and not linked: QuotaVault only
  drives the official `tailscale` CLI, when the user chooses to enable remote
  access to the phone, to serve the local mobile web app through Tailscale
  Funnel. Tailscale's own license terms apply to that software.
- **go-qrcode** (`github.com/skip2/go-qrcode`), MIT License. Renders the QR
  code shown by the Tailscale setup wizard.
- **Pretendard** font, SIL Open Font License 1.1, and provider icons from
  **lobe-icons**, MIT License, as noted in the README's third-party assets
  table.

Provider logos (Anthropic, OpenAI, Google, xAI and others) are trademarks of
their respective owners and are used only to identify the services whose
usage QuotaVault displays.
