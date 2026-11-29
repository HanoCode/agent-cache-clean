# Plugin packages (in-repo demos)

Each subdirectory here is a **plugin package**: a unit of extension SenseScrub can
`install`, `uninstall`, `update`, `enable` and `disable`. The demos are safe to
install — they define a fictional agent (`demoagent`, `~/.demoagent`) that never
exists on a real machine, so installing and scanning them touches nothing.

| Package | Kind | What it shows |
| --- | --- | --- |
| `demo-agent/` | declarative | The smallest useful plugin: a `plugin.yaml` plus one `agents/*.yaml`. |
| `demo-native/` | native | A plugin that ships a per-platform executable and contributes agents over the stdio JSON-RPC protocol. |
| `demo-native-src/` | — | Source for `demo-native`'s binary, built with [`pluginsdk`](../pluginsdk) (see `../plugins.md`). |

Install one from this repo (no network needed):

```
sensesearch plugins install local:./plugins/demo-agent
sensesearch plugins list
sensesearch plugins uninstall demo-agent
```

The full development spec — package format, the declarative reference, the native
protocol and its **deletion-authority boundary**, the safety model, and the
marketplace — is in [`plugins.md`](../plugins.md). The architecture behind it is
in [`docs/PLUGINS.md`](../docs/PLUGINS.md).
