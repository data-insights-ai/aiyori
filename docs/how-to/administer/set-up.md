# Set up a workspace

Everything for admins is under **Administration**, which only admins see.
Work through this list once, in this order, before you invite everyone.

1. **Name and logo.** In **Administration → Workspace**, under **Name and
   logo**, choose **Edit** and enter the **Name**, the **Default
   language** and the **Time zone**. Add a **Logo** under **Logo**.
   The name and logo are also the installed app's name and icon on
   phones and computers; without a logo it shows Aiyori's. Use a square
   logo of 512 pixels or more for a sharp icon. An app installed before
   follows a change: Chrome, Edge and Android on a later start, and they
   may ask the person first; an iPhone or iPad keeps the name and icon it
   was added with until it is added to the Home Screen again.
2. **Rules.** On the same page, set who may create channels, invite
   people and create groups, and how long people may edit their messages
   ([Workspace rules](rules.md)).
3. **Sign-on.** If your organization has a sign-on provider, add it under
   **Administration → Single sign-on** ([Single
   sign-on](sign-on.md)).
4. **Retention.** Under **Administration → Retention**, decide how long
   messages are kept ([Data](data.md#retention)).
5. **AI providers and costs.** Under **Administration → AI → AI providers
   and usage**, choose who pays, add the organization's AI provider and set limits
   ([AI](ai.md)).
6. **Assistants.** Under **Administration → Agents**, create the
   assistants everyone may use ([AI](ai.md#create-assistants-for-everyone)).
7. **Integrations.** Set up slash commands, meeting tools and GIF search
   ([Integrations](integrations.md)).
8. **Invite people.** Under **Administration → People**, choose **Invite
   people** ([People and accounts](people.md#invite-people)).

Coming from Mattermost? Import its history before step 8
([Data](data.md#import-from-mattermost)).

## What the server must provide

Push notifications and the daily email digest also need your server to
be set up for them. Until it is, people see **This server sends no push
notifications** or **This server sends no mail** in their notification
settings. Ask whoever runs your server.
