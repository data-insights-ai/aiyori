# People and accounts

## Invite people

1. Go to **Administration → People** and choose **Invite people**.
2. Under **Email addresses**, enter one address per line, or add a CSV
   file with an address and a role on each line.
3. Choose the **Role** for lines without one.
4. Choose **Create … invitations**. The button counts the addresses.
5. Copy each link and send it to its person yourself. Aiyori sends no
   mail.

A link works once, within 24 hours, and is shown only now.

## Invite guests

A **guest** reads and writes only in the channels you invite them to. They
see only the people in those channels, browse no channels, join or
create none, and see no groups. Each channel with a guest says so above
its messages, and a guest has a **Guest** badge wherever their name is
shown.

1. Go to **Administration → People** and choose **Invite guest**.
2. Under **Email addresses**, enter one address per line.
3. Under **Channels**, choose 1 to 20 channels you are in.
4. Under **Access until**, choose the last day, 1 to 365 days from today
   (90 days unless you change it).
5. Choose **Create … invitations**, then copy each link and send it to its
   person yourself.

After the last day, Aiyori disables the account. To give more time, open
the guest (**Show → Guests** lists them), change **Access until** and
choose **Save end date**. **Make … a member** turns a guest into a
member; a member never becomes a guest. Only admins add a guest to
further channels.

## Help someone who lost their passkey

1. Go to **Administration → People** and open the person.
2. Under **Passkeys**, choose **Remove** beside the lost device's passkey
   and confirm. The sessions it started end at once; the account stays
   enabled.
3. If it was their only way to sign in, Aiyori keeps it: invite their
   email address again first, with the role their account has now. The
   link goes by mail to the account's address, not to you, so no admin
   can sign in as someone else. They open it, leave **Your name** empty
   and create a new passkey. Then remove the old one.

You recover only a member who joined through an invitation that came by
mail (the invitation dialog mails each link when the server sends mail).
Every other account is recovered only by the operator, with `aiyori
invite` on the server: an admin's or compliance account, a guest's, one
that joined through a link you were shown, with single sign-on or from
an import, one your identity provider manages or whose address it
changed. Without a mail server (`SMTP_HOST`), so is every account.

Under single sign-on only, the person has no passkey to lose: choose
**Send recovery invitations** instead of **Invite people**. The link
adds no passkey; they sign in through the provider, which links their
account ([Single sign-on](./sign-on.md#sso-only-and-emergency-access)).

Other admins' passkeys need a browser session; an admin API key removes
members' passkeys and those of its own admin.

## Change a name, a role, disable or delete an account

There are four **roles**: an **Admin** may use Administration; a
**Member** may not; a **Guest** works only in their channels (see
[Invite guests](#invite-guests)); a **Compliance** account works only with
[legal holds](legal-holds.md), which no admin sees.

1. Go to **Administration → People** and open the person.
2. Change their **Role**; or under **Name and title** choose **Edit**,
   change their **Name** or **Title** and choose **Save**; or choose
   **Disable** or **Delete**. A name or title the identity provider
   manages changes there, and the panel names the provider.

A new name shows at once everywhere: with their messages, in the
directory, on their profile. The audit log records **Name or title
changed** with which of the two changed, not the old or new text. A
disabled account keeps its name and title until you enable it.

A name or title is one line of up to 100 characters with at least one
visible character. Refused are line breaks and tabs, characters that turn
the text's direction around, invisible characters such as the zero-width
space, blank fillers, and private-use or unassigned characters. The
zero-width joiners that Persian and Indic names and emoji such as 👨‍💻
need are allowed between two visible characters, and an emoji's
variation selector right after it (❤️). Flags made of tag characters,
such as those of England, Scotland and Wales, are refused; country flags
are not. Letters that only look alike are not refused. A name or title
your identity provider or an import sends is never refused for this:
Aiyori drops what it may not have, uses the address's local part for a
name with nothing visible left, and clears such a title.

**Disable** ends every sign-in and key of the account at once, until you
choose **Enable**. **Delete** removes the account for good: their
messages stay under **Removed account**. What a legal hold covers stays,
and the deletion names it.

## Service accounts

A **service account** has no passkey. It acts only through its API keys.

1. Go to **Administration → Service accounts** and choose **New service
   account**.
2. Enter its **Name** and choose **Create service account**.
3. Choose **New key for** its name and pick what the key may do.

To stop a service account, such as a bot brought over from Mattermost,
open it and choose **Disable** with its name. Its keys end at once and
its messages stay. **Enable** brings it back; it then needs a new key.

When the workspace's rules let only admins create service accounts,
people can no longer create one of their own, issue it a key, connect a
tool to it or change its webhook. The ones they have keep working with
the keys and webhooks they have. To stop such an account, disable it
here like any other.

See [Build an agent](../build-an-agent.md) for keys and scopes.

## Groups

A **group** such as `@backend` notifies all its members. Adding a group
to a channel adds its members once. Linking it keeps the channel in step
with the group: see [Link a group to a channel](../use/write.md#link-a-group-to-a-channel).

1. Go to **Settings → Groups** and choose **New group**.
2. Enter a **Handle**, a name and the first members.

The workspace's rules decide who may create groups.

As an admin, give a group **default channels**: link it to each channel
under **Details → Members → Linked groups** and tick **Default channel of
the group**, for private channels too. Only an admin removes a default
link. Everyone who joins the group joins those channels; who leaves it
leaves the ones they had only through it. Guests never join through a
group.

### Groups from the sign-in

If your identity provider has no SCIM provisioning, its sign-in can set
a group's members. The provider must send a groups claim: the OIDC
`groups` claim, or a SAML attribute named `groups` (Entra ID sends
`http://schemas.microsoft.com/ws/2008/06/identity/claims/groups`).

1. Open the group under **Settings → Groups**.
2. Under **Sign-on group claim**, choose **Edit**, pick the **Provider**
   and enter the **Value in the claim**: Okta sends the group's name,
   Entra ID its object ID.
3. Choose **Save**.

At each sign-in through that provider, the person joins the group if the
claim names it and leaves it if not. Members then change only this way.
A group that SCIM manages takes no claim, and a claim never changes one.

Entra ID leaves out the groups when a person has more than 200 (150 in
SAML) and points to Microsoft Graph instead. Aiyori does not follow it:
that person's groups stay as they are, and the audit log shows **Group
claim not applied**. Filter the claim to the groups assigned to the
application, or use SCIM.

Every join and leave through a group is in the audit log with the group,
and the person gets a notification.
