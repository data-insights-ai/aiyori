# Single sign-on

People can sign in with your organization's account beside their
passkeys: Google Workspace, Microsoft Entra ID, another OpenID Connect
provider or a SAML 2.0 identity provider. Add each provider under
**Administration → Single sign-on → Add provider**.

| Case | What happens |
|---|---|
| A new colleague's address is in one of the provider's domains and the provider confirms it | they get a member account at their first sign-in |
| An import created their account and nobody has signed in to it | the first sign-in takes that account over |
| The account has a passkey or is linked already | it is never linked by its address; its owner links the provider under **Settings → Devices** |
| You remove a provider | its links go for good, also if you add it again. Aiyori first says how many links go and how many people then have no way to sign in; invite those again. |

Google, Entra and SAML providers send no logout: a session ends when the
person signs out here or when you disable the account.

## Google Workspace

In the [Google Cloud console](https://console.cloud.google.com/), in a
project of your organization:

1. Open **Google Auth Platform → Branding** (formerly **OAuth consent
   screen**), enter the app name and support address, and under
   **Audience** choose **Internal**.
2. Under **Data access**, add the scopes `openid`, `email` and `profile`.
3. Under **Clients**, choose **Create client**, application type **Web
   application**.
4. In Aiyori, choose **Add provider** and **Google Workspace**. Enter a
   **Name**, the **Client ID** and **Client secret** from step 3, and
   under **Create accounts for these e-mail domains** the primary domain
   and every secondary domain whose people should sign in. Choose **Save
   provider**.
5. Copy the **Redirect URL** that Aiyori shows into **Authorized redirect
   URIs** of the client and save it.

Google confirms an address by the organization's primary domain, also
for a secondary domain, so list the primary domain even if nobody's
address is on it. A private Google account opened with a company address
gets no account.

## Microsoft Entra ID

In the [Microsoft Entra admin center](https://entra.microsoft.com/):

1. Go to **Entra ID → App registrations** and choose **New registration**.
   Enter a name and choose **Accounts in this organizational directory
   only (Single tenant)**. Choose **Register**.
2. On the app's **Overview**, copy the **Application (client) ID** and
   the **Directory (tenant) ID**.
3. Under **Certificates & secrets**, choose **New client secret** and copy
   its **Value**. It is shown only once.
4. Under **Token configuration**, choose **Add optional claim**, token type
   **ID**, and tick `email` and `xms_edov`. Accept when the admin center
   offers to turn on the Microsoft Graph `email` permission. Without
   `xms_edov` nobody gets an account through Entra: only this claim says
   that the tenant verified the address's domain.
5. Under **API permissions**, make sure Microsoft Graph has the delegated
   permissions `openid`, `email` and `profile`, and grant admin consent.
6. In Aiyori, choose **Add provider** and **Microsoft Entra ID**. Enter a
   **Name**, the **Tenant ID** and **Client ID** from step 2, the
   **Client secret** from step 3 and your domains under **Create accounts
   for these e-mail domains**. Choose **Save provider**.
7. In the app registration, under **Authentication**, add the platform
   **Web** with the **Redirect URL** that Aiyori shows. Leave
   **Front-channel logout URL** empty.

- Entra sends `email` only for a user whose **Email** (**Properties →
  Contact Information**) is set, and `xms_edov` is `true` only when that
  address is on a verified domain of your tenant. The tenant's
  `<name>.onmicrosoft.com` domain counts as verified.
- A change to the app registration or to a user can take up to half an
  hour to reach the tokens.
- One provider serves one tenant. Aiyori refuses `common`,
  `organizations`, `consumers` and domain names as tenant ID, and tokens
  from other tenants. For another tenant, add another provider.

## Another OpenID Connect provider

For any provider with OpenID Connect discovery, such as Keycloak, Okta or
Authentik. Add Google and Entra as **Google Workspace** or **Microsoft
Entra ID**; they are refused here.

1. At your provider, create a confidential client for the authorization
   code flow.
2. In Aiyori, choose **Add provider** and **Other OpenID Connect**. Enter
   a **Name**, the **Issuer** (its https address), the **Client ID**, the
   **Client secret** and your domains under **Create accounts for these
   e-mail domains**. Choose **Save provider**.
3. Register the **Redirect URL** and the **Back-channel logout URL** that
   Aiyori shows at your provider.

The provider must send `email_verified` for an address to create an
account. A provider on a private network needs its host and port under
**Administration → Internal hosts**
([allow an internal host](integrations.md#allow-an-internal-host)).

## SAML 2.0

For an identity provider that speaks SAML, such as Okta, Microsoft Entra
ID or AD FS. People start the sign-in on Aiyori's sign-in page; a tile in
the identity provider's portal must open `https://<your Aiyori>/sign-in`,
because Aiyori refuses answers it did not ask for.

1. In Aiyori, choose **Add provider** and **SAML 2.0** and enter a
   **Name**. Tick **This identity provider verifies e-mail addresses**
   only if every address it sends is confirmed; only then do your domains
   under **Create accounts for these e-mail domains** create accounts.
   Choose **Save provider**. It signs nobody in until step 3.
2. Set up the application at the identity provider (below) with the
   **Entity ID (audience)**, the **Assertion consumer service (ACS) URL**
   and the **Service provider metadata URL** that Aiyori shows. It must
   sign its assertions (not only the response), send a persistent NameID
   that never changes, the address as `email` and the name as
   `displayName`.
3. In Aiyori, choose **Edit** on the provider, paste the identity
   provider's **Metadata** or give its **Metadata URL**, and choose **Save
   provider**.

**Okta:** under **Applications → Create App Integration** choose **SAML
2.0**.

1. Enter the ACS URL as **Single sign-on URL** and the entity ID as
   **Audience URI (SP Entity ID)**.
2. Choose **Persistent** as **Name ID format** and, as **Application
   username**, **Custom** with `user.getInternalProperty("id")`: the Okta
   user ID, which stays when a username or address changes.
3. Add the attribute statements `email` (user.email) and `displayName`
   (user.displayName).
4. Under **Show Advanced Settings** set **Assertion Signature** to
   **Signed**.
5. Copy the **Metadata URL** from the app's **Sign On** tab into Aiyori.

**Microsoft Entra ID:** under **Enterprise applications → New application
→ Create your own application**, choose **Integrate any other
application**, then **Single sign-on → SAML**.

1. Under **Users and groups**, add the people or groups who may sign in.
   **Assignment required** is on; Entra refuses everyone else.
2. Under **Basic SAML Configuration** enter the entity ID as
   **Identifier** and the ACS URL as **Reply URL**.
3. Under **Attributes & Claims** set the **Unique User Identifier** to
   `user.objectid` with the format **Persistent**. Add a claim named
   `displayname`, namespace `http://schemas.microsoft.com/identity/claims`,
   source attribute `user.displayname`; without it the name is the user
   principal name.
4. Under **SAML Certificates** keep **Signing Option** at **Sign SAML
   assertion** and copy the **App Federation Metadata Url** into Aiyori.

Entra's SAML does not say whether an address's domain is verified, and
any tenant admin can set a user's **Email** to any domain. Aiyori
therefore disables **This identity provider verifies e-mail addresses**
for Entra's SAML: it signs in only people who already have a link
(through an invitation or **Settings → Devices**). To create accounts,
add Entra as **Microsoft Entra ID** instead, or use
[provisioning (SCIM)](./provisioning.md).

- Aiyori fetches the metadata from its URL every day, so a new signing
  certificate is trusted before it is used.
- Metadata of another entity ID is refused and recorded in the audit
  log. For another identity provider, add a new provider.
- The key Aiyori signs its requests with stays for the provider's life
  (ten years); a new key needs a new provider.

## SSO only and emergency access

Everyone signs in with your provider. One or two emergency admin
accounts and guests keep their passkeys, so a broken provider locks
nobody out.

1. Under **Emergency accounts**, choose **Edit**, tick one or two admins
   who have a passkey, and choose **Save emergency accounts**.
2. Under **Single sign-on rules**, tick **Single sign-on only** and choose
   **Save rules**.
3. Read what it ends and choose **Turn on**.

| Turning it on | |
|---|---|
| signs out and deletes the passkeys of | everyone but the emergency accounts and guests |
| revokes | pending invitations, except guests' and the operator's |
| keeps | service accounts and API keys |

The confirmation counts the members who lose their only way in: they
had a passkey and never signed in through the provider. Aiyori never
hands their account to a sign-in by its address. Once SSO only is on,
send them a recovery invitation: under **Administration → People**,
choose **Send recovery invitations** and enter their addresses. Each
link goes by mail to the member's address, never to you; they open it
and sign in through the provider, which links their account. You
recover only a member whose address is confirmed
([People](./people.md#help-someone-who-lost-their-passkey)); the
operator recovers everyone else, every admin included (below).

While it is on, only guests are invited and members recovered; new
people get an account through the provider's domains. A recovery, and
while SSO only is on every invitation, is accepted through a provider
only when it vouches for exactly the invited address; a provider is
trusted with the accounts it links, so tell members to accept only
through your organization's provider, and keep providers that let anyone
register switched off while SSO only is on. The last emergency account with
a passkey cannot be taken off the list, demoted, disabled or deleted,
and keeps its last passkey. An admin taken off the list, or demoted,
loses their passkeys. Every step is in the audit log.

If an emergency account lost its passkeys, the operator runs
`aiyori invite` for its address on the server
([Operations](../../../deploy/OPERATIONS.md#the-first-admin)); the link
adds a new passkey. While SSO only is on, it adds one only to an
emergency account; anyone else, such as an admin without a link, opens
the link and signs in through the provider, which links their account.

## When a sign-in is refused

The sign-in page says why, and the audit log records the reason.

| Message | Cause |
|---|---|
| "Your organization did not confirm this address" | The address is in the provider's domains, but the provider did not confirm it. Google: not a Workspace account of that domain. Entra: `xms_edov` is missing or `false` (step 4). |
| "No account belongs to this sign-in yet" | With Entra, also: the user has no **Email**, so Entra sent no address. |
| "This sign-in is for another address than the invitation's" | A recovery, or under SSO only any invitation, was accepted with a provider account of another address, or one the provider did not verify. |
