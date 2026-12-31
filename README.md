# blick

Check unread Outlook emails, Teams chats, and your next meeting from the terminal.

## What blick is

blick replaces as much day-to-day Outlook and Teams usage as fits the keyboard. The aperture is deliberately narrow: it surfaces the things that need action right now (unread mail, unread chats, the meeting that's about to start) and gives you keyboard verbs to reply, mark read, compose, or join. It is not where you go to search history, organize folders, browse Teams channels, or take a call. Teams stays the place for calls and meetings, permanently.

Unread mail means the Inbox folder, the same count Outlook badges. Junk Email, Deleted Items, and anything a rule filed elsewhere stay out of the queue. `search` still covers the whole mailbox so a legitimate message that landed in Junk can be found; those hits carry a `[junk]` marker, render links as text only, and refuse to save or open attachments, the same restrictions Outlook puts on that folder.

Scope grows by friction, not by speculation. If something missing bites in real use it goes on the list; if it doesn't, it doesn't. The Graph API is the outer limit on what blick can do, but blick deliberately doesn't try to expose everything Graph offers.

## Install

### Debian and Ubuntu

Add the [Excelano apt repository](https://excelano.com/apt/) once (one-time setup):

```sh
curl -fsSL https://excelano.com/apt/setup.sh | sudo sh
```

Then install it, so `apt upgrade` keeps it current:

```sh
sudo apt install blick-cli
```

`sudo apt install blick` instead installs it together with [Blick for the Linux desktop](https://github.com/excelano/blick-dart), the same panel in its own window.

The [tray](#tray) shows in GNOME only through the AppIndicator extension, which Debian's GNOME does not turn on by itself. On Debian, install and enable it:

```sh
sudo apt install gnome-shell-extension-appindicator
gnome-extensions enable ubuntu-appindicators@ubuntu.com
```

Then log out and back in, since GNOME loads a newly installed extension only at login; if the enable step said the extension does not exist, run it again once logged back in. `gnome-extensions list --enabled` shows whether it is on. Ubuntu's desktop has the same extension on already.

### Windows

With [WinGet](https://learn.microsoft.com/windows/package-manager/), so `winget upgrade` keeps it current:

```powershell
winget install Excelano.blick
```

Or download the `windows_amd64` zip from the [releases page](https://github.com/excelano/blick-cli/releases) and unzip it.

### Build from source

```bash
git clone https://github.com/excelano/blick-cli
cd blick-cli
go build ./cmd/blick
mv blick ~/bin/
```

`go.mod` names the Go toolchain it needs.

## Setup

You'll need an Azure app registration before `blick` can authenticate. Both options below assume you've already installed the binary.

### Option A: Automated (requires Azure CLI)

```bash
curl -fsSL https://raw.githubusercontent.com/excelano/blick-cli/main/setup.sh -o setup.sh
chmod +x setup.sh
az login
./setup.sh
```

(Or if you installed via apt, `setup.sh` ships at `/usr/share/doc/blick-cli/setup.sh`.)

### Option B: Manual (Azure portal)

1. Go to [Azure Portal](https://portal.azure.com) → Microsoft Entra ID → App registrations
2. **New registration**
   - Name: `blick`
   - Supported account types: Accounts in this organizational directory only
3. **Authentication** → Add a platform → Mobile and desktop applications
   - Check `https://login.microsoftonline.com/common/oauth2/nativeclient`
   - Enable **Allow public client flows** (required for device code flow)
   - Save
4. **API permissions** → Add a permission → Microsoft Graph → Delegated permissions, and add each one in the [Permissions](#permissions) table (the two `Chat` scopes only for Teams chat support)
5. Copy **Application (client) ID** and **Directory (tenant) ID** from the Overview page

Create the config file:

```bash
mkdir -p ~/.config/blick
cat > ~/.config/blick/config.json << 'EOF'
{
    "client_id": "YOUR_CLIENT_ID_HERE",
    "tenant_id": "YOUR_TENANT_ID_HERE",
    "enable_teams": true
}
EOF
```

### Admin Consent

By default, none of these Graph permissions require admin consent: all of them, including the Chat scopes, are user-consentable. Some tenants tighten the default and require admin consent for one or more of these; if yours does, ask your IT admin to grant consent:

```bash
az ad app permission admin-consent --id YOUR_CLIENT_ID
```

If a specific scope is blocked, the corresponding feature degrades: set `"enable_teams": false` to skip Teams chat. If `Presence.ReadWrite` is blocked, `blick presence` won't work but everything else does. The address book seed (`blick contacts seed`) needs `People.Read`; if that's blocked, add entries with `blick contacts add`, or open the whole book in your editor with `blick contacts edit`.

## Usage

```
$ blick

  📅 Standup with Tony — in 47 min · 10:30 AM — Online

  💬 unread chats (2):
    1. Sam P. — "quick question on timeline"    (32 min ago · 9:20 AM)
    2. Riley T. — "can you check the numbers"   (1 hour ago · 8:51 AM)

  📧 unread emails (3):
    3. Alex K. — "Deck revisions"              (10 min ago · 9:42 AM)
    4. Jordan R. — "RE: Contract draft"         (1 hour ago · 8:53 AM)
    5. Newsletter — "Weekly digest"             (3 hours ago · 6:48 AM)

  Common commands:
    <N>      view               r        refresh
    <N>r     reply-all          q        quit
    <N>d     done               h        help

blick> 3
  (shows full email body)

blick> 1r
  Reply in Sam P.:
  (end with `.` on a line by itself, or Ctrl-C to cancel)
  > Should be ready by EOD tomorrow.
  > Let me know if you want to walk through it on a call.
  > .
  Sent.

blick> 5d
  Marked as read: Weekly digest

blick> x
  All marked as read.
```

Each short command has a full-word equivalent: `reply 1`, `done 5`, `refresh`, `exit`, `quit`, `help`, `today`. Type `h` (or `help`) at the prompt for the full reference.

### Marking, moving and undoing

`unmark 5` marks an item unread again after a mistaken `5d`, and `flag 5` and `unflag 5` set and clear Outlook's follow-up flag, which the list shows as ⚑. All four verbs also take a group of the listed emails in place of the number:

| Group | Emails |
|---|---|
| `done sender 5` | from the same address as email 5 |
| `done subject 5` | with the same subject, replies and forwards included |
| `done focused`, `done other` | in that half of Outlook's Focused Inbox |
| `done notices` | cancellations and other people's answers to meetings, not invitations |
| `done lists` | from mailing lists |
| `done external` | from outside your own domain |

`delete 5` moves an email to Deleted Items, and `move 5 <folder>` to any folder, one inside another as `Projects/Audit` where the name alone is not enough. `restore mail today` and `restore chat today` mark unread again everything from today that you have read. `undo` takes back the last of these changes, then the one before it, for as long as blick stays open.

`thread 5` shows the email's whole conversation, newest first. `copy sender 5` puts the sender's address on the clipboard, and `copy chat 1` a chat's link; on Linux that needs `wl-clipboard` on Wayland or `xclip` on X11.

### Drafts and refreshing

The dashboard lists the newest 10 unread emails, and `mail all` reloads it with all of them.

When a refresh fails, the dashboard keeps what it last loaded, says what it could not load, and marks the prompt until a refresh succeeds. When a send fails, the message is saved: `drafts` lists what is there, `drafts resume <id>` shows the text so you can add to it and send, and `drafts delete <id>` removes it. All three also work from the shell, as `blick drafts`.

### Meetings

`t` (or `today`) shows the full calendar for the day, with past events dimmed, the current event highlighted and overlapping ones marked:

```
$ blick today

  Tuesday, June 9, 2026

      9:00 AM – 9:30 AM    Daily standup            Online
     10:30 AM – 11:00 AM   Tony 1:1                 Online
      1:00 PM – 2:00 PM    Project review · now     Online
      4:00 PM – 5:00 PM    Demo prep                Conf Room A

  4 events · 3h scheduled
```

Inside blick, `today` also numbers the meetings `m1`, `m2` and on, for the verbs that take one. `conflicts` lists the overlapping meetings in pairs, and works from the shell too. `late m2` tells the organizer in a Teams chat that you are running a few minutes late.

`accept m2`, `tentative m2` and `decline m2` answer that one meeting. `accept 5`, with the number of an invitation in the list, answers what the invitation is for, which can be a whole series. Either way the organizer is told and the invitation is marked read. These need the permission that `"enable_rsvp": true` asks for; see [Optional permissions](#optional-permissions).

## Files

- `~/.config/blick/config.json`: client ID, tenant ID, and feature flags
- `~/.config/blick/token.json`: cached OAuth token (auto-created), encrypted at rest where the platform keeps a key that survives a reboot, plaintext at mode 0600 otherwise
- `~/.config/blick/contacts.json`: address book, encrypted the same way; `blick contacts edit` opens it in `$VISUAL`, or `$EDITOR`, and seals what you save
- `~/.config/blick/drafts/`: a message saved here if a send fails, in plaintext, until `drafts resume` sends it or `drafts delete` removes it

See [SECURITY.md](SECURITY.md) for how the encryption works on each platform and what happens where it is not available.

## Permissions

Each is a delegated Microsoft Graph permission; [Admin Consent](#admin-consent) covers tenants that restrict them.

| Permission | What it does |
|---|---|
| User.Read | Verify authentication |
| Mail.ReadWrite | Read and mark-read emails |
| Mail.Send | Send new emails and reply-all to existing ones |
| Calendars.Read | Show next meeting and today's calendar |
| Presence.ReadWrite | Set and read your Teams presence (`blick presence`) |
| People.Read | Seed the address book from frequently-contacted people |
| Chat.ReadWrite | Read/reply Teams chats |
| Chat.Create | Start new 1:1 chats with address-book contacts |

### Optional permissions

Two features need more than the permissions above, so blick asks for them only when `config.json` turns the feature on:

| Setting | Permission | What it does |
|---|---|---|
| `"enable_rsvp": true` | Calendars.ReadWrite, in place of Calendars.Read | `accept`, `tentative` and `decline` |
| `"enable_ooo": true` | MailboxSettings.ReadWrite | `ooo on` and `ooo off` |

After changing either one, run `blick logout` and then `blick`, and approve the new permission when you sign in.

## Presence

Set your Teams status from the shell:

```bash
blick presence busy       # available | busy | dnd | brb | away | offline
blick presence busy 2h    # hold it for a time, from 5m to 24h
blick dnd 30m             # Do Not Disturb for half an hour
blick presence            # no argument reports your current status
blick status set "Back at 3"   # the Teams status message; status clear removes it
blick ooo on              # Outlook's automatic replies; ooo off stops them
```

All of them work the same way inside blick, where `p` is short for `presence`. `ooo on` keeps the reply text Outlook already has and shows it; see [Optional permissions](#optional-permissions) for the setting it needs.

The mechanic is Graph's `setUserPreferredPresence` (the same override the
Teams status picker writes), paired with a `setPresence` session so the
status shows even with no Teams client running. A manually set status takes
precedence over Teams' own session-level state.

Microsoft presence is activity-driven. `busy`,
`dnd`, `brb`, and `offline` hold as a solid status, but `available` will
drift to "AvailableIdle" and eventually Away without an active client sending
activity, which a command that runs and exits cannot do. A manually set status also lapses after a few hours as its
session expires; re-run the command (or drive it from cron) to refresh.

## Tray

On Linux, `blick tray` puts the orb from the iOS app's icon in the desktop's top bar: blue when there is unread mail or chat, the same items the dashboard lists, and gray when there is nothing. Its menu shows the counts and the next meeting, and offers Open blick, which starts the dashboard in `$TERMINAL` (or `x-terminal-emulator` when that is unset), Join meeting when the next meeting has a Teams link, and Refresh. It checks again every two minutes.

The tray signs in from the cached token alone, because it has no terminal to show a device code in. Run `blick` once in a terminal to sign in first. When the token is missing or refused, or Microsoft can't be reached, the orb fades and the menu says which, and the tray keeps retrying, so a sign-in made later in a terminal is picked up on the next check.

The icon is a StatusNotifierItem. KDE and most other desktops show these natively; GNOME needs the AppIndicator extension, which [Install](#debian-and-ubuntu) covers. `blick tray` starts the tray in the background and returns, writing its log to `~/.cache/blick/tray.log`; `blick tray --foreground` keeps it in the terminal instead. Only one tray runs per session, so a second `blick tray` exits.

To start the tray at each login, run `blick tray --autostart yes`; `blick tray --autostart no` stops that. Neither starts or stops the tray that is running now.
