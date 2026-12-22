# Workspace rules

1. Go to **Administration → Workspace**.
2. Under **Rules**, choose **Edit** and set:
   - **Who may create channels**, **Who may invite people**, **Who may
     create groups**, **Who may add custom emoji**, **Who may create
     polls** and **Who may create agents that run outside (each person
     their own)**: **Everyone** or **Admins only**. Polls are posted only
     where the person may post; for agents, see [Agents](agents.md#create-and-stop-agents).
   - **Options per poll**: the most options a poll offers, 2 to 20.
   - **Notify a whole channel (@channel) up to (members)**: in channels
     of at most this size, every member may notify everyone. Channel
     owners and admins always may; 0 leaves it to them.
   - **Editing allowed for (minutes)** and **Deleting allowed for
     (minutes)**: how long after posting people may change or delete a
     message. 0 means always.
   - **Largest file (MB)** and **Files per message**.
   - **Previews of new links**: whether new messages get a preview (the
     title and description) of the pages they link to. Off, no new link
     is fetched anywhere; previews already shown stay, and turning it on
     again fetches nothing for older links, nor for a message posted or
     edited while it was off. Channel owners and each
     person can also turn off previews of their own new links.
   - **End-to-end encrypted channels**: whether members may make a
     private channel end-to-end encrypted. Off in a new workspace. Aiyori
     and its admins can't read those channels, nor search, keep or export
     their text. Turning it off keeps the encrypted channels there are.
3. Choose **Save**.

**Statistics** on the same page shows how much the workspace is used:
counts only, never content.

