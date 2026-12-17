# Operator

**A Kubernetes operator to install and manage Agent, Factory, Vault and Hub.**

The operator aims to make the platform a native part of a Kubernetes cluster:
you describe what you want to run as custom resources, and the operator
installs, configures, upgrades and repairs the components to match.

## Status

Project definition stage: there is no code yet. The points below describe the
intended direction, not available features.

## Planned capabilities

- **Custom resources per component:** declare an Agent, Factory, Vault or Hub
  installation and its settings as Kubernetes resources.
- **Reconciliation:** keep each installation in the declared state, and repair
  drift or failed workloads.
- **Upgrades:** roll components to a new version in a controlled order.
- **Status reporting:** show the health and version of each installation in the
  resource status.

## License

To be decided.
