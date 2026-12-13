# Mattermost import format

What the import does with each field of a Mattermost bulk export
(`mmctl export create`, format version 1, as Mattermost 11 writes it).
The steps of a run are in the [data handbook](../how-to/administer/data.md).
Each field is:

- **Imported**: Aiyori keeps it, as the row says.
- **Read**: used to decide something, not kept.
- **Not imported**: dropped, for the reason given.

`internal/modules/imports/internal/mattermost/reference_test.go` fails
when this page and the decoder disagree.

Rules for many rows:

- Files the JSONL names (`path`, `image`, `profile_image`) are relative
  to the archive's `data/` directory.
- Running again, with the same or a newer export, adds to earlier
  messages what they lack: files, reactions, pins, saves, mentions,
  acknowledgements. It never restores a message deleted since, keeps a
  person's edits here, and does not bring back a reaction or
  acknowledgement withdrawn here. It adds nobody to a channel an
  earlier run created: its owners choose its members now.
- A person's own settings (language, clock, send key, density, theme,
  notification levels, keywords, status, avatar) are set only on an
  account the import made whose person has never signed in or linked a
  sign-on, only while each is at its default, and only once.
- A line with a time before 2000 or more than 5 minutes after the upload
  is skipped.

### `version`

| Field | Aiyori |
|---|---|
| `version` | Read: only version 1; the first line must be it. |
| `info.*` | Not imported: generator, release, creation time and scope say nothing about the content. |

### `role`

All fields not imported: Aiyori's roles (admin, member, guest,
compliance) are fixed.

### `scheme`

All fields not imported: Aiyori has no permission schemes.

### `team`

| Field | Aiyori |
|---|---|
| `name` | Read: the admin picks one team; it becomes the organization. |
| `display_name` | Read: shown when the admin picks the team. |
| `type`, `allow_open_invite` | Not imported: people come by invitation. |
| `description` | Not imported: the workspace has its own name and rules. |
| `scheme` | Not imported: see `scheme`. |

### `channel`

| Field | Aiyori |
|---|---|
| `team` | Read: only the picked team's channels are imported. |
| `name` | Imported: the channel's name, made valid, with a number when it is taken. |
| `display_name` | Imported: the description when there is no purpose and the name differs. |
| `type` | Imported: `O` public, `P` private. |
| `header` | Imported: the topic. |
| `purpose` | Imported: the description. |
| `deleted_at` | Imported: archived at that time. |
| `scheme` | Not imported: see `scheme`. |

### `user`

| Field | Aiyori |
|---|---|
| `username` | Read: keys the person; `@username` mentions become mentions of their account. |
| `email` | Imported: the address of a new account; an existing account with it is suggested. |
| `first_name` | Imported: with `last_name` the display name. |
| `last_name` | Imported: see `first_name`. |
| `nickname` | Imported: the display name when there is no first and last name. |
| `delete_at` | Imported: a deactivated person becomes a disabled account with their messages. |
| `teams[].name` | Read: a person of the picked team, or of no team, is imported. |
| `teams[].channels[].name` | Imported: the person joins the channel. |
| `teams[].channels[].roles` | Imported: `channel_admin` makes them an owner when their account is new or an admin chose it; an account only suggested by its address joins as a member. |
| `teams[].channels[].favorite` | Imported: the channel goes into their favorites. |
| `teams[].channels[].notify_props.desktop` | Imported: their level for the channel, where they have none yet. |
| `teams[].channels[].notify_props.mark_unread` | Imported: `mention` mutes the channel for them. |
| `profile_image` | Imported: the avatar, checked as an upload; exported only with `--include-profile-pictures`. |
| `locale` | Imported: the language when it is English, German or Spanish. |
| `notify_props.desktop` | Imported: the person's level. |
| `notify_props.mobile` | Read: the level when there is no desktop one. |
| `notify_props.mention_keys` | Imported: the keywords, without the person's own name. |
| `custom_status.emoji` | Imported: the status's emoji by short code; a custom emoji leaves only the text. |
| `custom_status.text` | Imported: its text. |
| `custom_status.expires_at` | Imported: when it ends; an ended status is left out. |
| `theme` | Imported: Onyx and Indigo as dark, Denim, Sapphire and Quartz as light; a custom theme leaves "auto". |
| `military_time` | Imported: the 24-hour (`true`) or 12-hour clock. |
| `message_display` | Imported: `compact` as compact, `clean` as comfortable. |
| `send_on_ctrl_enter` | Imported: Ctrl or Cmd with Enter sends (`true`), else Enter. |
| `teams[].roles`, `roles` | Not imported: an imported person is a member; admins are chosen in Aiyori. |
| `auth_service`, `auth_data`, `password` | Not imported: people sign in with passkeys or single sign-on. |
| `teams[].channels[].mention_count`, `mention_count_root`, `urgend_mention_count`, `msg_count`, `msg_count_root`, `last_viewed_at` | Not imported: imported history is read. |
| `email_interval`, `notify_props.email`, `teams[].channels[].notify_props.email` | Not imported: the import turns on no mail. |
| `teams[].theme`, `position`, `link_previews`, `custom_status.duration`, `sync_drafts`, `tutorial_step`, and the other `notify_props` and display settings | Not imported: Aiyori has no such setting. |

### `bot`

| Field | Aiyori |
|---|---|
| `username` | Read: keys the bot; it is brought in only when the admin confirms it. |
| `display_name` | Imported: the service account's name. |
| `profile_image` | Imported: the service account's avatar. |
| `owner` | Not imported: the admin who started the run owns the service account. |
| `description`, `delete_at` | Not imported: service accounts have no description; the admin picks the bots. |

### `emoji`

| Field | Aiyori |
|---|---|
| `name` | Imported: the custom emoji's name; a name the workspace has keeps its emoji. |
| `image` | Imported: the image, checked as an emoji upload. |

### `post`

A post in a channel. Its replies are in `reply`.

| Field | Aiyori |
|---|---|
| `team` | Read: only the picked team's posts are imported. |
| `channel` | Read: the channel the message goes to. |
| `user` | Read: the author; a post of someone not imported is skipped with its replies. |
| `type` | Read: system messages (`system_…`) are skipped; others are messages. |
| `message` | Imported: the text, `@username` as mentions. |
| `props.attachments` | Imported: message attachments as text after the message. |
| `create_at` | Imported: the message's time. |
| `edit_at` | Imported: marked edited at that time, with the last text. |
| `flagged_by` | Imported: saved for each person who flagged it. |
| `reactions[].user` | Imported: who reacted. |
| `reactions[].emoji_name` | Imported: a standard emoji by short code, else a custom emoji by name. |
| `reactions[].create_at` | Imported: when. |
| `attachments[].path` | Imported: the file, its type detected from its bytes. |
| `is_pinned` | Imported: pinned while the channel has room. |
| `replies` | Imported: see `reply`. |
| `thread_followers[].user` | Imported: the person follows the thread, read to its end. |
| `metadata.priority.priority` | Imported: `important` or `urgent`; another level is standard. |
| `metadata.priority.requested_ack` | Imported: the message asks for acknowledgement. |
| `acknowledgements[].user` | Imported: who acknowledged, once each; an unknown person is reported. |
| `acknowledgements[].acknowledged_at` | Imported: when. |
| `props.attachments[].actions` | Not imported: buttons call an integration that is not imported. |
| `props.attachments[].image_url`, `thumb_url`, `author_icon`, `footer_icon` | Not imported: images from another server are not fetched. |
| `props.attachments[].color`, `author_link`, `footer`, `ts`, `id` | Not imported: no place in text. |
| `props.from_webhook`, `override_username`, `webhook_display_name`, `override_icon_url` | Not imported: the message stays under the webhook's owner. |
| `props.from_bot`, `from_plugin` | Not imported: the author's account says whether it is a bot. |
| `props.boards` | Not imported: Mattermost Boards are not imported. |
| Other `props` (system messages, reminders, calls, previews, notices) | Not imported: their text, if any, is imported. |
| `thread_followers[].last_viewed`, `unread_mentions` | Not imported: imported history is read. |
| `metadata.embeds`, `files`, `emojis`, `images`, `reactions` | Not imported: derived from the post. |

### `reply`

A reply in a thread. A reply to a post that brings nothing, or whose
thread's first message was deleted here, becomes a top-level message.
Fields as in `post`, except where the row says otherwise.

| Field | Aiyori |
|---|---|
| `user` | Read: as `post`. |
| `type` | Read: as `post`. |
| `message` | Imported: as `post`. |
| `props.attachments` | Imported: as `post`. |
| `create_at` | Imported: as `post`. |
| `edit_at` | Imported: as `post`. |
| `flagged_by` | Imported: as `post`. |
| `reactions[].user` | Imported: as `post`. |
| `reactions[].emoji_name` | Imported: as `post`. |
| `reactions[].create_at` | Imported: as `post`. |
| `attachments[].path` | Imported: as `post`. |
| `is_pinned` | Imported: as `post`. |
| `metadata.priority.priority` | Read: a reply has no priority; dropped. |
| `metadata.priority.requested_ack` | Read: dropped, as `metadata.priority.priority`. |
| `acknowledgements[].user` | Read: checked as a name; a reply asks for no acknowledgement. |
| `acknowledgements[].acknowledged_at` | Read: checked as a time. |

### `direct_channel`

| Field | Aiyori |
|---|---|
| `participants[].username` | Imported: the members of the direct or group conversation (Mattermost 9 and later). |
| `participants[].notify_props.desktop` | Imported: as the user's channel level, for the conversation. |
| `participants[].notify_props.mark_unread` | Imported: as the user's channel `mark_unread`. |
| `members` | Imported: the members, as exports before Mattermost 9 name them. |
| `favorited_by` | Imported: the conversation goes into these people's favorites. |
| `participants[].scheme_user`, `scheme_admin`, `scheme_guest` | Not imported: conversation members have no roles. |
| `participants[]` counts, `last_viewed_at` and other `notify_props` | Not imported: as the user's. |
| `shown_by` | Not imported: Aiyori lists every conversation a person is in. |
| `header` | Not imported: direct conversations have no topic. |

### `direct_post`

As `post`, in the conversation `channel_members` names.

| Field | Aiyori |
|---|---|
| `channel_members` | Read: the conversation the message goes to. |
| `user` | Read: as `post`. |
| `type` | Read: as `post`. |
| `message` | Imported: as `post`. |
| `props.attachments` | Imported: as `post`. |
| `create_at` | Imported: as `post`. |
| `edit_at` | Imported: as `post`. |
| `flagged_by` | Imported: as `post`. |
| `reactions[].user` | Imported: as `post`. |
| `reactions[].emoji_name` | Imported: as `post`. |
| `reactions[].create_at` | Imported: as `post`. |
| `attachments[].path` | Imported: as `post`. |
| `is_pinned` | Imported: as `post`. |
| `replies` | Imported: see `reply`. |
| `thread_followers[].user` | Imported: as `post`. |
| `metadata.priority.priority` | Imported: as `post`. |
| `metadata.priority.requested_ack` | Imported: as `post`. |
| `acknowledgements[].user` | Imported: as `post`. |
| `acknowledgements[].acknowledged_at` | Imported: as `post`. |
| `thread_followers[].last_viewed`, `metadata.*` | Not imported: as `post`. |
