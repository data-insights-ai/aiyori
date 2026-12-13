# Provisioning (SCIM)

Your identity provider can create, change and deactivate accounts and
groups in Aiyori, so a new colleague has an account on their first day and
a leaver loses access at once. Aiyori speaks SCIM 2.0, as Okta and
Microsoft Entra ID use it.

Provisioning builds on single sign-on: set up the provider under
**Administration → Single sign-on** first. Then, under **Administration →
Provisioning (SCIM)**, choose **Connect a provider** and pick it. Aiyori
shows two values for the provider's console:

- the **SCIM endpoint**, such as `https://chat.example.com/api/v1/scim/v2`;
- the **token**. It is shown only once and is valid for one year. **New
  token** replaces it; the old one stops at once.

Only this token provisions. Any other API key, an admin's too, is refused.

## What the provider changes

- **New people** become members with a link to the provider, so they sign
  in with single sign-on without an invitation. A pending invitation for
  their address is withdrawn.
- **Name and address** are the provider's. People and admins cannot change
  them in Aiyori; the account shows "Managed by" and the provider's name.
- **Title**: when the provider sends a `title`, it is the person's position
  and only the provider changes it; map the job title to `title` in the
  provider's attribute mapping. Without one, people keep their own title.
- **Deactivating** a person disables the account and ends its sessions.
  Activating it again enables it, unless an admin disabled the account.
- **Deleting** a person in the provider disables the account. The data
  stays until an admin deletes the account under **Administration →
  People**. If the provider creates the person again, the account comes
  back.
- **Groups** become user groups marked "Managed by" the provider. Only the
  provider changes their name and members.

An account that exists before the provider creates it (an invited
colleague, say) is not taken over by its address: the provider gets an
error until you hand it over. Open the connection, choose the account
under **Hand over an existing account** and enter the provider's id for
the person (Okta: the user id; Entra ID: the object id).

The provider cannot change an emergency account while the workspace is
SSO only, and cannot deactivate the last admin.

The connection shows when the provider last called and the last request
Aiyori refused, with its reason. **Remove the provisioning** stops the
token; the accounts and groups the provider created stay. Removing the
sign-on provider removes its provisioning too.

## Okta

1. In the Okta Admin Console, open the app integration you created for
   single sign-on, then **General → App Settings → Edit** and set
   **Provisioning** to **SCIM**.
2. Under **Provisioning → Integration**, enter the **SCIM endpoint** as the
   **SCIM connector base URL**, `userName` as the **Unique identifier
   field for users**, and choose the supported actions **Push New Users**,
   **Push Profile Updates** and **Push Groups**.
3. Choose **HTTP Header** as the **Authentication Mode** and paste the
   token. **Test Connector Configuration**, then **Save**.
4. Under **Provisioning → To App**, enable **Create Users**, **Update User
   Attributes** and **Deactivate Users**.
5. Assign people and groups to the app; push groups under **Push Groups**.

Okta sends its user id as `externalId`, the subject of its sign-ins, so
nothing needs mapping.

## Microsoft Entra ID

1. In the Microsoft Entra admin center, open **Enterprise applications**
   and the application you use for single sign-on, then **Provisioning →
   Get started**, and set **Provisioning Mode** to **Automatic**.
2. Under **Admin Credentials**, enter the **SCIM endpoint** as the
   **Tenant URL** and the token as the **Secret Token**. **Test
   Connection**, then **Save**.
3. Under **Mappings → Provision Microsoft Entra ID Users**, map
   `objectId` to `externalId` (the default maps `mailNickname`): Aiyori's
   sign-in with Entra ID knows people by their object id. Keep
   `userPrincipalName` to `userName`, and make sure it is the person's
   email address.
4. Assign users and groups under **Users and groups**, set **Provisioning
   Status** to **On** and save. Entra provisions every 40 minutes;
   **Provision on demand** tries one person at once.

A SAML application whose people Entra provisions works the same way: set
the SAML **Unique User Identifier** (name ID) to `user.objectid`, the
subject the provisioned link has.
