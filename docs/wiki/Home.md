# Tessaly wiki

This wiki is for people who work on Tessaly's code: how each part works inside, its API, how to build and test it, and how releases are made.

To learn how to install and use Tessaly, read the user docs at [tessaly.dev/docs](https://tessaly.dev/docs/).

These pages are published from [`docs/wiki/`](https://github.com/tessaly-dev/tessaly/tree/main/docs/wiki) in the main repo. To change a page, open a pull request there.

- [Dev setup](Dev-setup): build and test Tessaly locally
- [Sign in](Sign-in): how the token, passkeys, sessions and `tess auth reset` work, and the auth API
- [Your work](Your-work): how the Home list and the Board group workspaces
- [Repositories](Repositories): repo records and their API
- [Workspaces](Workspaces): branches, worktrees, states, the diff and their API
- [Scripts](Scripts): setup, dev, test and cleanup scripts from the repo, the trust check and their API
- [Agents](Agents): the generic adapter, the terminal and their API
- [Permissions](Permissions): permission modes per workspace, how chat and terminal agents follow them, and their API
- [Pull requests](Pull-requests): how shipping, code hosts and check status work, and their API
- [Notifications](Notifications): push notifications, how they are encrypted and sent, and their API
- [Updates](Updates): the new version check, its channels and its API
- [Releasing](Releasing): how maintainers cut a signed release
- [Threat model](Threat-model): the security controls in the code today

Tessaly is in early development. Pages are added as features land.
