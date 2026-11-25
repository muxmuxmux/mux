# Account data exports

An import is optional during network setup. The account connects normally and the user can skip
import setup. On Accounts, each supported account has a separate import entry alongside the
account under its network, for example **Messenger Import**. Import settings, progress, errors,
schedule and **Forget** belong to that entry. A sign-in problem in Import shows there without
marking an otherwise working chat account as needing attention.

## File imports

**LinkedIn Import** reads the provider's ZIP or an extracted `Connections.csv`. It keeps the first
and last name, profile URL, shared email address, company, position and connection date.

**Messenger Import** reads Facebook's JSON export ZIP or the extracted friends JSON. It keeps the
names and friendship dates. Friends that share a name are kept apart. A current friend can link to
Messenger through a unique exact full name on both sides, as described in
[people.md](people.md#merge-rules).

The import belongs to the selected provider account. The file picker opens the archive through a
document descriptor and reads only the entries used for the import. It never extracts an archive
onto the device. An import is applied only after parsing succeeds. A newer file replaces that
account's imported directory data. **Forget** removes that import's data and leaves the chat
account and its conversations in place. Removing the account from the device also removes its
import. Imports created before account scoping remain accessible as **Earlier Import** entries
until the user chooses to forget them.

A removed-friend entry has no stable profile identifier. A removed name alone cannot link to a
contact or appear in the directory. Showing its history requires a verified way to identify
the person.

## Guided exports

During guided setup, the user signs in and confirms their account. For supported providers, most
fills the export form and submits it in the WebView after checking each selection. If it cannot
verify a step, the WebView switches to manual guidance. For Meta, the import can reuse the chat
account session if accepted by the provider. An import keeps its encrypted sign-in until its
schedule ends, with **Sign out** available. The default schedule is every three months.

The shared guided flow is planned after the file import repair. Google Photos Takeout is its first
integration, followed by Facebook, Instagram and LinkedIn. Those recipes may retain message counts
and first and last message dates without bodies, the user's employers and schools for shared
history, and a count of followers they do not follow back. See the
[network catalogue](plan/networks-catalogue.md) for export potential when adding a network.
