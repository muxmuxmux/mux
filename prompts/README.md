# Prompt and tool template index

Open the folder for a prompt or tool to find its request and the templates
that go with it. Each request starts in `request.mustache`. That folder's
`includes/` holds its private fragments and `responses/` holds its own
outcomes, where applicable. Shared Mustache fragments live in [includes/](includes/).
The [tool runtime](tool-runtime/) holds common replies and validation that
multiple prompts or tools use.

The [interactive request](muxai/interactive/request.mustache) and the
[incoming request](muxai/background-incoming/request.mustache) include the same
[assistant identity and trust instructions](includes/muxai/identity.mustache) and [Matter guidance](includes/muxai/matters.mustache).
Incoming turns add their [background instructions](includes/muxai/background-incoming.mustache)
and receive the scoped source input separately as untrusted data. Interactive
turns can add [Calendar guidance](muxai/interactive/includes/calendar-creation.mustache). The
[clock wrapper](muxai/clock/request.mustache) adds the current local
time before each model call.

| Request | Includes and replies |
|---|---|
| [Interactive Mux AI](muxai/interactive/request.mustache) | [Clock](muxai/clock/includes/clock-only.mustache), [quoted page context](muxai/interactive/includes/page-context.mustache), [active Matter index](muxai/interactive/includes/followup-active-index.mustache), [selected Matter](muxai/interactive/includes/followup-selected-detail.mustache), [tool result envelope](tool-runtime/responses/wire-envelope.mustache) |
| [Incoming Mux AI](muxai/background-incoming/request.mustache) | [Incoming instructions](includes/muxai/background-incoming.mustache), [shared Matters](includes/muxai/matters.mustache), [tool result envelope](tool-runtime/responses/wire-envelope.mustache) |
| [Scheduled run](muxai/scheduled/request.mustache) | [Scheduled-run outcomes](muxai/scheduled/responses/), [request foreground action](tools/mux__needs_tap/responses/success.mustache), [send receipt](tool-runtime/responses/cards/sent.mustache), [send not confirmed](tool-runtime/responses/cards/uncertain-send.mustache) |
| [Rule run](muxai/rule/request.mustache) | [Shared assistant instructions](includes/muxai/base.mustache), [rule-match label](muxai/rule/includes/rule-match-label.mustache), [background limits validation](tool-runtime/responses/background-settings-validation.mustache) |
| Historical [arrival batch](analyzer/arrival-batch/request.mustache) and [targeted trigger](analyzer/targeted-trigger/request.mustache) | [Candidate index](includes/analyzer/candidates.mustache) and [retained inspection](analyzer/active-candidates/request.mustache) for legacy decision records and offline replay. |
| [Compaction system](muxai/compaction/request.mustache) and [user prompt](muxai/compaction/request-user.mustache) | [Prior span label](muxai/compaction/includes/span-label.mustache), [history envelope](tool-runtime/responses/wire-envelope.mustache) |
| [Gemini Nano translation](translation/gemini-nano/request.mustache) | The on-device model emits translated text as requested by the entry point. |
| [External MCP initialization](mcp/client-initialization/request.mustache) | The separate client protocol uses the registered descriptions and handler data below, with its own session rules. |

## Tool requests and replies

The names below are the Mux AI provider wire names. Each [tool folder](tools/) contains
its declaration and its own outcomes. For a model round, Core removes the profile input
and injects the verified profile during invocation. It adds the shared
[reason field](tool-runtime/includes/tool-reason.mustache) to offered schemas.
Two shared broker tools, `mux__list_profiles` and `mux__search_docs`, are for
external MCP. Native availability, the turn's verified intent and its live
approval policy determine the actual offer.

The same [broker result](tool-runtime/responses/broker-result.mustache) and
[wire envelope](tool-runtime/responses/wire-envelope.mustache) carry typed records,
arrays and fields to both provider APIs. A pre-execution review can leave
a call waiting with no result. The shared paths cover
[review needed](tool-runtime/responses/review-required.mustache),
[declined](tool-runtime/responses/review/declined.mustache),
[expired](tool-runtime/responses/review/expired.mustache),
[changed approval](tool-runtime/responses/review/action-changed.mustache),
[tool unavailable](tool-runtime/responses/tool-not-found.mustache),
[device permission](tool-runtime/responses/permission-missing.mustache),
[blocked policy](tool-runtime/responses/blocked-policy.mustache) and
[unrecognized action request](tool-runtime/responses/request-not-recognized.mustache).
Other failures use a [status](tool-runtime/responses/status.mustache) or
[status with bounded message](tool-runtime/responses/status-message.mustache)
entry after broker validation. The host can supply an in-app receipt
without placing its metadata in the corresponding model result.

| Tool declaration | Tool-specific response files |
|---|---|
| [`mux__blast_save`](tools/mux__blast_save/request.mustache) | [failure](tools/mux__blast_save/responses/failure.mustache), [review](tools/mux__blast_save/responses/review.mustache), [success](tools/mux__blast_save/responses/success.mustache) |
| [`mux__blast_send`](tools/mux__blast_send/request.mustache) | [failure](tools/mux__blast_send/responses/failure.mustache), [review](tools/mux__blast_send/responses/review.mustache), [success](tools/mux__blast_send/responses/success.mustache) |
| [`mux__calendar_create`](tools/mux__calendar_create/request.mustache) | [failure](tools/mux__calendar_create/responses/failure.mustache), [review](tools/mux__calendar_create/responses/review.mustache), [success](tools/mux__calendar_create/responses/success.mustache), [unknown](tools/mux__calendar_create/responses/unknown.mustache) |
| [`mux__calendar_event_create`](tools/mux__calendar_event_create/request.mustache) | [failure](tools/mux__calendar_event_create/responses/failure.mustache), [review](tools/mux__calendar_event_create/responses/review.mustache), [success](tools/mux__calendar_event_create/responses/success.mustache), [unknown](tools/mux__calendar_event_create/responses/unknown.mustache) |
| [`mux__cancel_followup`](tools/mux__cancel_followup/request.mustache) | [success](tools/mux__cancel_followup/responses/success.mustache), [schedule validation](muxai/scheduled/responses/validation.mustache) |
| [`mux__create_matter`](tools/mux__create_matter/request.mustache) | Scoped tool result, with approval when required by the turn. |
| [`mux__notify_matter`](tools/mux__notify_matter/request.mustache) | A one-time local notification for an exact Matter, with scoped authorization. |
| [`mux__chat_action`](tools/mux__chat_action/request.mustache) | [failure](tools/mux__chat_action/responses/failure.mustache), [review](tools/mux__chat_action/responses/review.mustache), [success](tools/mux__chat_action/responses/success.mustache) |
| [`mux__delete_draft`](tools/mux__delete_draft/request.mustache) | [failure](tools/mux__delete_draft/responses/failure.mustache), [review](tools/mux__delete_draft/responses/review.mustache), [success](tools/mux__delete_draft/responses/success.mustache) |
| [`mux__edit_followup`](tools/mux__edit_followup/request.mustache) | [success](tools/mux__edit_followup/responses/success.mustache), [schedule validation](muxai/scheduled/responses/validation.mustache) |
| [`mux__find_matter_tracking`](tools/mux__find_matter_tracking/request.mustache) | Scoped exact Tracking record and eligible facts bound to the source. |
| [`mux__get_blast`](tools/mux__get_blast/request.mustache) | [failure](tools/mux__get_blast/responses/failure.mustache), [success](tools/mux__get_blast/responses/success.mustache) |
| [`mux__get_calendar_event`](tools/mux__get_calendar_event/request.mustache) | [typed broker data](tool-runtime/responses/broker-result.mustache), [failure](tools/mux__get_calendar_event/responses/failure.mustache) |
| [`mux__get_capabilities`](tools/mux__get_capabilities/request.mustache) | [failure](tools/mux__get_capabilities/responses/failure.mustache), [success](tools/mux__get_capabilities/responses/success.mustache) |
| [`mux__get_chat`](tools/mux__get_chat/request.mustache) | [success](tools/mux__get_chat/responses/success.mustache) |
| [`mux__get_draft`](tools/mux__get_draft/request.mustache) | [typed broker data](tool-runtime/responses/broker-result.mustache) |
| [`mux__get_email`](tools/mux__get_email/request.mustache) | [typed broker data](tool-runtime/responses/broker-result.mustache), [failure](tools/mux__get_email/responses/failure.mustache) |
| [`mux__get_followups`](tools/mux__get_followups/request.mustache) | [typed broker data](tool-runtime/responses/broker-result.mustache), [failure](tools/mux__get_followups/responses/failure.mustache) |
| [`mux__get_matters`](tools/mux__get_matters/request.mustache) | [Typed broker data](tool-runtime/responses/broker-result.mustache). |
| [`mux__get_graph_state`](tools/mux__get_graph_state/request.mustache) | [success](tools/mux__get_graph_state/responses/success.mustache) |
| [`mux__get_message`](tools/mux__get_message/request.mustache) | [typed broker data](tool-runtime/responses/broker-result.mustache), [failure](tools/mux__get_message/responses/failure.mustache) |
| [`mux__get_operation`](tools/mux__get_operation/request.mustache) | [success](tools/mux__get_operation/responses/success.mustache) |
| [`mux__get_person`](tools/mux__get_person/request.mustache) | [failure](tools/mux__get_person/responses/failure.mustache), [success](tools/mux__get_person/responses/success.mustache) |
| [`mux__get_story`](tools/mux__get_story/request.mustache) | [typed broker data](tool-runtime/responses/broker-result.mustache), [failure](tools/mux__get_story/responses/failure.mustache) |
| [`mux__list_accounts`](tools/mux__list_accounts/request.mustache) | [failure](tools/mux__list_accounts/responses/failure.mustache), [success](tools/mux__list_accounts/responses/success.mustache) |
| [`mux__list_blasts`](tools/mux__list_blasts/request.mustache) | [failure](tools/mux__list_blasts/responses/failure.mustache), [success](tools/mux__list_blasts/responses/success.mustache) |
| [`mux__list_calendar_events`](tools/mux__list_calendar_events/request.mustache) | [failure](tools/mux__list_calendar_events/responses/failure.mustache), [success](tools/mux__list_calendar_events/responses/success.mustache) |
| [`mux__list_calendars`](tools/mux__list_calendars/request.mustache) | [success](tools/mux__list_calendars/responses/success.mustache) |
| [`mux__list_chat_members`](tools/mux__list_chat_members/request.mustache) | [failure](tools/mux__list_chat_members/responses/failure.mustache), [success](tools/mux__list_chat_members/responses/success.mustache) |
| [`mux__list_drafts`](tools/mux__list_drafts/request.mustache) | [failure](tools/mux__list_drafts/responses/failure.mustache), [success](tools/mux__list_drafts/responses/success.mustache) |
| [`mux__list_followups`](tools/mux__list_followups/request.mustache) | [success](tools/mux__list_followups/responses/success.mustache) |
| [`mux__list_messages`](tools/mux__list_messages/request.mustache) | [failure](tools/mux__list_messages/responses/failure.mustache), [success](tools/mux__list_messages/responses/success.mustache) |
| [`mux__list_profiles`](tools/mux__list_profiles/request.mustache) | [failure](tools/mux__list_profiles/responses/failure.mustache), [success](tools/mux__list_profiles/responses/success.mustache) |
| [`mux__list_routes`](tools/mux__list_routes/request.mustache) | [failure](tools/mux__list_routes/responses/failure.mustache), [success](tools/mux__list_routes/responses/success.mustache) |
| [`mux__list_stories`](tools/mux__list_stories/request.mustache) | [failure](tools/mux__list_stories/responses/failure.mustache), [success](tools/mux__list_stories/responses/success.mustache) |
| [`mux__message_action`](tools/mux__message_action/request.mustache) | [failure](tools/mux__message_action/responses/failure.mustache), [review](tools/mux__message_action/responses/review.mustache), [success](tools/mux__message_action/responses/success.mustache) |
| [`mux__needs_tap`](tools/mux__needs_tap/request.mustache) | [card](tools/mux__needs_tap/responses/card.mustache), [phrase](tools/mux__needs_tap/responses/phrase.mustache), [success](tools/mux__needs_tap/responses/success.mustache) |
| [`mux__propose_rule`](tools/mux__propose_rule/request.mustache) | [success](tools/mux__propose_rule/responses/success.mustache), [validation](tools/mux__propose_rule/responses/validation.mustache) |
| [`mux__query_graph`](tools/mux__query_graph/request.mustache) | [failure](tools/mux__query_graph/responses/failure.mustache), [success](tools/mux__query_graph/responses/success.mustache) |
| [`mux__save_draft`](tools/mux__save_draft/request.mustache) | [failure](tools/mux__save_draft/responses/failure.mustache), [review](tools/mux__save_draft/responses/review.mustache), [success](tools/mux__save_draft/responses/success.mustache) |
| [`mux__schedule_followup`](tools/mux__schedule_followup/request.mustache) | [success](tools/mux__schedule_followup/responses/success.mustache), [schedule validation](muxai/scheduled/responses/validation.mustache) |
| [`mux__search`](tools/mux__search/request.mustache) | [success](tools/mux__search/responses/success.mustache) |
| [`mux__search_chats`](tools/mux__search_chats/request.mustache) | [success](tools/mux__search_chats/responses/success.mustache) |
| [`mux__search_contacts`](tools/mux__search_contacts/request.mustache) | [failure](tools/mux__search_contacts/responses/failure.mustache), [success](tools/mux__search_contacts/responses/success.mustache) |
| [`mux__search_docs`](tools/mux__search_docs/request.mustache) | [success](tools/mux__search_docs/responses/success.mustache), [topics](tools/mux__search_docs/responses/topics.mustache) |
| [`mux__search_email`](tools/mux__search_email/request.mustache) | [failure](tools/mux__search_email/responses/failure.mustache), [success](tools/mux__search_email/responses/success.mustache) |
| [`mux__search_followups`](tools/mux__search_followups/request.mustache) | [typed broker data](tool-runtime/responses/broker-result.mustache), [failure](tools/mux__search_followups/responses/failure.mustache) |
| [`mux__search_matters`](tools/mux__search_matters/request.mustache) | [Typed broker data](tool-runtime/responses/broker-result.mustache). |
| [`mux__search_messages`](tools/mux__search_messages/request.mustache) | [failure](tools/mux__search_messages/responses/failure.mustache), [success](tools/mux__search_messages/responses/success.mustache) |
| [`mux__send_email`](tools/mux__send_email/request.mustache) | [failure](tools/mux__send_email/responses/failure.mustache), [review](tools/mux__send_email/responses/review.mustache), [success](tools/mux__send_email/responses/success.mustache) |
| [`mux__send_feedback`](tools/mux__send_feedback/request.mustache) | [failure](tools/mux__send_feedback/responses/failure.mustache), [review](tools/mux__send_feedback/responses/review.mustache), [success](tools/mux__send_feedback/responses/success.mustache) |
| [`mux__send_message`](tools/mux__send_message/request.mustache) | [failure](tools/mux__send_message/responses/failure.mustache), [review](tools/mux__send_message/responses/review.mustache), [success](tools/mux__send_message/responses/success.mustache) |
| [`mux__update_followup`](tools/mux__update_followup/request.mustache) | [failure](tools/mux__update_followup/responses/failure.mustache), [review](tools/mux__update_followup/responses/review.mustache), [success](tools/mux__update_followup/responses/success.mustache) |
| [`mux__update_matter`](tools/mux__update_matter/request.mustache) | Scoped tool result, with approval when required by the turn. |
| [`mux__update_matter_tracking`](tools/mux__update_matter_tracking/request.mustache) | Scoped tool result with the exact evidence and resulting Tracking state. |
| [`phone__alarm__open_clock`](tools/phone__alarm__open_clock/request.mustache) | [success](tools/phone__alarm__open_clock/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__battery__get`](tools/phone__battery__get/request.mustache) | [success](tools/phone__battery__get/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__camera__capture_photo`](tools/phone__camera__capture_photo/request.mustache) | [success](tools/phone__camera__capture_photo/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__clipboard__copy_text`](tools/phone__clipboard__copy_text/request.mustache) | [success](tools/phone__clipboard__copy_text/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__clipboard__paste_text`](tools/phone__clipboard__paste_text/request.mustache) | [success](tools/phone__clipboard__paste_text/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__contacts__pick`](tools/phone__contacts__pick/request.mustache) | [success](tools/phone__contacts__pick/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__device__get`](tools/phone__device__get/request.mustache) | [success](tools/phone__device__get/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__flashlight__off`](tools/phone__flashlight__off/request.mustache) | [success](tools/phone__flashlight__off/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__flashlight__on`](tools/phone__flashlight__on/request.mustache) | [success](tools/phone__flashlight__on/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__location__current`](tools/phone__location__current/request.mustache) | [success](tools/phone__location__current/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__network__get`](tools/phone__network__get/request.mustache) | [success](tools/phone__network__get/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__notifications__status`](tools/phone__notifications__status/request.mustache) | [success](tools/phone__notifications__status/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__photo__pick`](tools/phone__photo__pick/request.mustache) | [success](tools/phone__photo__pick/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__sensors__sample`](tools/phone__sensors__sample/request.mustache) | [success](tools/phone__sensors__sample/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |
| [`phone__tts__speak`](tools/phone__tts__speak/request.mustache) | [success](tools/phone__tts__speak/responses/success.mustache), [native failures](tool-runtime/responses/phone/failure.mustache) |

## Shared tool failures

Exact host text comes from the relevant shared validation entry. The broker retains the typed class. Common model failure handling uses the status and review templates above.

- [Invalid tool arguments](tool-runtime/responses/validation/arguments/failure.mustache)
- [Blast](tool-runtime/responses/validation/blast/failure.mustache)
- [Calendar](tool-runtime/responses/validation/calendar/failure.mustache)
- [Chat](tool-runtime/responses/validation/chat/failure.mustache)
- [Date range](tool-runtime/responses/validation/date_range/failure.mustache)
- [Draft](tool-runtime/responses/validation/draft/failure.mustache)
- [Lookup](tool-runtime/responses/validation/lookup/failure.mustache)
- [People](tool-runtime/responses/validation/people/failure.mustache)
- [Profile](tool-runtime/responses/validation/profile/failure.mustache)
