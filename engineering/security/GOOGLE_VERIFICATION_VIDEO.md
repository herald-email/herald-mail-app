# Herald Google OAuth verification recording plan

Attach the final recording to the [release evidence checklist](GOOGLE_VERIFICATION_READINESS.md). This is a recording plan only.

## Required content and installation

Google asks for the complete OAuth flow, the full English consent screen with the submitted scopes, and the app features that use those scopes. Start with Herald installed unless the reviewer specifically requests installation evidence. Follow [Google's demo video instructions](https://support.google.com/cloud/answer/13804565?hl=en), checked 20 December 2026 UTC.

- [ ] Confirm the project and production Desktop OAuth client with the owner before recording. The Cloud project ID supplied for this verification is `herald-mail-494415`; this checklist has not inspected Console branding, publishing status, client IDs or submitted scopes. Match the branding and client to the submission.
- [ ] Briefly show `herald -version` and launch the release candidate. Do not show build secrets or a source-build tutorial.
- [ ] Use a dedicated Google test account with invented email and event content. Disable desktop notifications and close unrelated windows before recording.
- [ ] Keep Google consent in English and expand the permission details. Use a dedicated test account so earlier grants do not obscure permissions. Show every distinct Google authorization workflow offered by the app, including account-add or Calendar reconnect paths if presented separately.
- [ ] Keep the full authorization grant visible. Do not record passwords, MFA codes, access/refresh tokens, or the callback URL containing an authorization code.

## Suggested sequence

Allow roughly five to seven minutes and extend the recording as needed to show each workflow. Use brief narration or captions to connect each action to its purpose.

| Approximate time | Show | Suggested narration |
| --- | --- | --- |
| 0:00–0:20 | Herald version, launch, public homepage/privacy-policy links | “Herald is a desktop mail and calendar client. This is the release candidate under review.” |
| 0:20–1:30 | Fresh Google setup, include Calendar, account selection, all consent permissions in English, grant and return to Herald | “The user connects their Google account and grants only the permissions used by these features.” |
| 1:30–2:30 | Open an invented email, toggle unread/read and archive then restore it | “Herald reads mail and changes message state. Read-only Gmail permission would not support these actions.” |
| 2:30–3:45 | Select a Google calendar, open a test event and create/edit/delete an event with no attendees | “Herald lists calendars and lets the user manage events on calendars they can access.” |
| 3:45–5:00 | In Settings → AI, show actual destinations, default No, separate background and MCP choices and how revocation blocks subsequent requests | “Google authorization does not automatically authorize AI or MCP sharing. The user reviews recipients and chooses each permission.” |
| 5:00–5:45 | Save No and show the corresponding feature refuses a new request. Restart Herald and demonstrate the connected account works again | “Consent can be revoked for future requests. Herald reloads the saved credentials using the configured protected store.” |
| Optional appendix | Sanitized validation evidence and Keychain item metadata, without showing its password | “On this Mac, Keychain stores the OAuth tokens. Configuration contains references.” |

Show Google scope use in the main recording. Include the Keychain appendix only when applicable to the recorded host. Do not claim that a video alone completes a restricted-scope security assessment.

## Scope coverage

Each requested scope needs a visible, concrete use in the real app. The rows below reflect the intended scope set pending production confirmation.

| Scope | Evidence to show |
| --- | --- |
| `openid` and `email` (returned as `userinfo.email`) | Google login establishes account identity. Herald displays the connected email address and associates the correct sources. |
| `gmail.modify` | Read test mail and change message state through archive/restore or read/unread. Avoid permanently deleting mail. |
| `calendar.calendarlist.readonly` | Fetch and display the user's Google calendar list, then select a calendar. |
| `calendar.events` | Display test events and create/edit/delete a test event on a calendar the test account can edit. |

- [ ] Check the actual consent screen against the submitted scopes before recording. Do not add scopes merely for the video.
- [ ] If demonstrating sending mail, use an explicitly authorized recipient. Sending is not required for the archive/read-state demonstration above.
- [ ] Use no attendees for event mutations so the recording sends no invitations.
- [ ] Demonstrate additional OAuth entry points if the final UI exposes them. Do not assume the initial combined Mail + Calendar flow covers a separate reconnect workflow.
- [ ] Show a declined permission, a deliberate retry, and the linked-service disconnect and reconnect paths. Use only a dedicated synthetic identity.

## AI and MCP segment

The recording should show the actual data-sharing behavior and choices. Use only [reviewed provider routes](GOOGLE_PROVIDER_ELIGIBILITY.md) for Google data, even when the test account contains invented content. Demonstrate unreviewed integrations only in a separate offline fixture with no Google data.

- [ ] Show the chat, embedding, and agent destinations without API keys.
- [ ] Show that all four permissions initially default to No and that selecting a provider does not itself grant sharing permission.
- [ ] Explicitly opt in to AI with synthetic mailbox content and demonstrate the relevant feature.
- [ ] Separately opt in to automatic indexing/classification/enrichment, or show it remains disabled without that permission.
- [ ] Use only a reviewed client and model route for Google data. Demonstrate MCP read consent and a harmless read, explain onward transfers, and show that actions require a separate permission and local approval.
- [ ] Save No and show a subsequent request is blocked. Explain that already-dispatched requests and previously shared data cannot be recalled.

## Export and reviewer handoff

The review team must be able to open the link. Prepare an unlisted YouTube video or another reviewer-accessible link. Keep personal mailboxes out of the recording.

- [ ] Review the final export for secrets, private mail, unrelated tabs, notification banners, and unreadable text.
- [ ] Verify the link opens without a separate access request and matches the deployed build shown.
- [ ] If a link was already submitted, keep it unchanged until the replacement is ready.
- [ ] Supply the new link through the review team's requested channel only after authorization.


## Rehearsal with synthetic content

Use a dedicated test mailbox for the recording. A local demo can rehearse navigation but cannot display real Google consent. Leave unapproved AI, MCP and automation routes disabled throughout a Google-connected recording.

| Prop | Content or action | Evidence to keep |
| --- | --- | --- |
| Mail | Create a message titled “Field trip checklist” with body “Pack a notebook for Friday.” Toggle read state, archive it and restore it. | English narration explaining why the mail scope needs write access. |
| Calendar | Create “Notebook pickup” on a writable test calendar with no attendees. Change the time and delete it. | Calendar selection and both the create and edit results. |
| Permissions | Show the recipient list and disabled sharing. Rehearse optional opt-in and revocation separately using only invented local data and a controlled recipient. | The selected settings and the refused follow-up after restarting. |
| Cleanup | Keep a separate synthetic mail source in the profile. Unpair Calendar, then remove the last linked service for the test identity and demonstrate the local status without displaying the callback or secrets. | A timestamped clip reference and the matching executable hash in the [worksheet](RELEASE_REVIEW.md). |

Herald requires at least one mail source. Before recording the cleanup step, add the replacement using only test data. Closing Herald or retiring the entire profile cannot demonstrate the in-app disconnect flow. Record any pending cleanup and the outcome after a restart.
