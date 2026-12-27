# AI calling and campaigns

This page covers the **AI** menu of the staff panel: AI agents that talk on the phone, monthly AI plans, press 1 campaigns, contact lists and the AI call log. It also explains what is charged and which limits apply.

You must follow the law of every country you call: consent, calling hours, caller ID, recording, and national do-not-call registers. The switch gives you tools for this, but it does not know the rules of any country. See [Rules you must set yourself](#rules-you-must-set-yourself).

## What you can do

| Goal | Where |
|---|---|
| Choose who runs the AI voices | **AI > AI Setup** |
| Write what an agent says and does | **AI > AI agents** |
| Sell AI minutes for a monthly fee | **AI > AI plans** |
| Call a list and play a message or connect an agent | **AI > P1 Campaigns** |
| Keep lists of people to call | **AI > Contact lists** |
| Read what was said and what it cost | **AI > AI call log** |

AI agents take part in calls made by campaigns: they speak as soon as the person answers, or after the person presses 1. An inbound number cannot be pointed at an AI agent, and an [IVR](ivr.md) has no step for one. For inbound destinations see [Numbers](numbers.md).

## Choose the AI provider

Open **AI > AI Setup** (the page title is **AI Overview**) and go to the **AI provider** card at the bottom.

| Provider | What it means |
|---|---|
| **Any Call (uses your Any Call API key)** | Agents live in your Any Call account and use its voices. Any Call bills the AI minutes to that account. |
| **ElevenLabs (your own key)** | You have your own ElevenLabs account. It bills you directly. This is the default choice. |
| **Off** | No new agents. It does not stop agents and campaigns you already have. Finished AI calls are still collected and charged. |

To stop customers, use the two **Customers may...** settings below.

New agents use the provider chosen here. Agents you already have keep the provider they were made with.

### Set up Any Call as the AI provider

1. Connect your Any Call API key in **System > Settings > Default provider**. See [Any Call link](any-call-link.md).
2. In the Any Call portal, subscribe to an AI plan. Without an active AI plan, agents cannot take calls.
3. In **AI > AI Setup**, set **AI provider** to **Any Call** and click **Save**.
4. Click **Test the key**. You should see **Any Call AI ready**. If you see **No active AI plan**, go back to step 2.
5. Check that you have an active trunk to Any Call with the host `sip.anycallagency.org`, using a line of the same Any Call account. Campaign calls reach the agents over that trunk. If there is none, the campaign pauses and shows the reason.

### Set up ElevenLabs

1. Create an API key in your ElevenLabs account.
2. In **AI > AI Setup**, set **AI provider** to **ElevenLabs (your own key)**.
3. Paste the key into **ElevenLabs API key** and click **Save**. The key is stored on your server and never shown again. To remove it, type `-` (a dash) and save.
4. Click **Test the key**. You should see **Key works**, with the characters used this month.
5. Click **Reload voices** and choose a **Default voice**.

Always save before you test. If you change the provider and press the test button first, the page asks you to save.

### Settings on this card

| Field | What it does | Default |
|---|---|---|
| **AI provider** | Who runs new agents | ElevenLabs |
| **ElevenLabs API key** | Your key | Empty |
| **API address** | Leave empty for the normal address | Filled in for you |
| **Voice model (text to speech)** | Used to speak campaign messages and the texts of [IVRs](ivr.md#texts) | `eleven_multilingual_v2` |
| **Default AI model for agents** | Used when an agent has no model of its own | `gpt-4o-mini` |
| **Default voice** | Used when an agent or message has no voice of its own. Without it, an agent uses the provider's voice, but a campaign message is refused with "Pick a voice for the message." The texts of IVRs always use this voice, and it must be one from ElevenLabs | Empty |
| **IVR texts read out a day (characters)** | The most characters of new [IVR](ivr.md#texts) texts that are read for all customers together in 24 hours. They are billed on your ElevenLabs account. 0 for none | 100,000 |
| **ElevenLabs SIP address** | Where calls to ElevenLabs agents are sent | Filled in for you |
| **AI sell price / min** | Starting price for new agents, for customers without an AI plan | |
| **AI cost / min** | What your AI provider charges you. Starting cost for new agents, used for margin figures | |
| **Campaign fee per 1,000 numbers** | Charged per number dialled, on its first attempt. 0 for none | |
| **Customers may create AI agents** | **No** hides all AI pages in the customer portal: AI plans, AI agents, AI call history and AI subscription | Yes |
| **Customers may run campaigns** | **No** hides **Campaigns** in the customer portal, with its contact lists and do-not-call list | Yes |
| **Most calls per second, per campaign** | Upper limit, 1 to 500 | 5 |
| **Most calls at once, per campaign** | Upper limit, 1 to 500. The same number also limits all campaigns together | 20 |

The ElevenLabs fields are hidden while Any Call is selected.

The last group, **Web Dialer and call events**, holds addresses for the browser phone. Leave these empty unless you know you need them. See [Web Dialer](web-dialer.md).

### Figures at the top of the page

The tiles show AI calls, minutes, live calls, today, revenue, provider cost and margin. The **Billing pipeline** card should read 0 in all three places:

| Counter | If it is not 0 |
|---|---|
| **finished calls not billed yet** | Wait a few minutes. Finished calls are billed every 5 minutes. |
| **calls stuck in progress** | The provider has not reported the end of a call. |
| **agents with a sync error** | Open **AI agents** and send the agent to the provider again. |

## AI agents

An agent is a voice with a greeting and a set of instructions.

### Create an agent

1. Open **AI > AI agents** and click **New agent**.
2. Fill in the fields below. The example buttons put a ready text into the instructions that you can edit.
3. Click **Create agent**. The switch creates the agent at your AI provider.

| Field | Notes |
|---|---|
| **Agent name** | Up to 80 characters |
| **Owner (billed account)** | Required. The customer who pays for its minutes |
| **Enabled** | Only enabled agents take campaign calls. If you disable an agent, campaigns that use it pause before the next call. Calls in progress finish |
| **Voice** | Pick a voice, then click **Preview** to listen |
| **Language** | 32 languages |
| **AI model** | ElevenLabs agents only |
| **First message (greeting)** | What the agent says first, up to 1,000 characters |
| **System prompt (instructions)** | Required, up to 20,000 characters. Say who the agent is, what it must do, what it must not say, and when to end the call |
| **Transfer number (optional)** | The number the agent can pass the caller to |
| **Max call length (seconds)** | 30 to 7200, default 600. Any Call agents: 30 to 3600 |
| **AI SIP address** | ElevenLabs agents only: the agent's phone number in ElevenLabs |
| **Sell price / min** | What the owner pays without an AI plan |
| **Your cost / min** | Used for margin figures |

An ElevenLabs agent without an **AI SIP address** cannot be used in a campaign. The campaign refuses to start.

### Change, resend or delete

- **Edit** changes the agent here and at the provider.
- **Send to Any Call again** or **Send to ElevenLabs again** repeats the update after an error.
- **View calls** opens the call log for that agent.
- **Delete** also removes the agent at the provider. It is refused while a running or paused campaign uses the agent.

The **Live AI calls** card on the same page refreshes every 3 seconds. Calls of Any Call agents may not be counted there while they are in progress. Look at **Overview > Live Calls** for every call on the switch.

## AI plans

An AI plan is a monthly fee with a price per minute and, if you want, some included minutes.

1. Open **AI > AI plans** and click **New plan**.
2. Fill in the fields and save.
3. Click **Assign customer** to put a customer on it, or let customers subscribe themselves in the portal.

| Field | Notes |
|---|---|
| **Plan name**, **Description** | Customers see these |
| **Monthly fee** | Taken from the customer's balance |
| **Per-minute rate** | Price after the included minutes are used |
| **Included minutes / month** | 0 for none. Unused minutes do not carry over |
| **Concurrent AI calls** | 0 means no limit, highest 500 |
| **Customers may subscribe themselves** | Default yes |
| **Enabled** | Disabled plans cannot be chosen |

How the monthly fee works:

- The first month is charged at once. Without enough balance the customer sees "Not enough balance for the first month".
- The plan renews every month and the included minutes start again.
- If the balance cannot cover a renewal, the plan is suspended. The customer then pays the agent's own price per minute. The switch keeps trying, and a new period starts when the fee is paid.
- Changing plan ends the old one. The old fee is not refunded.
- Cancelling does not refund the fee.
- A plan with customers on it cannot be deleted.

## What AI calls cost

AI seconds are rounded up to whole minutes.

`charge = (minutes - included minutes left) x price per minute`

The price per minute is the plan's rate if the customer has an active AI plan. If not, it is the agent's **Sell price / min**.

Example: a call of 3 minutes 10 seconds counts as 4 minutes. With 1 included minute left and a rate of $0.12, the charge is 3 x 0.12 = $0.36.

Three separate charges can appear for one campaign call:

| Charge | How it is worked out |
|---|---|
| AI minutes | As above |
| Phone minutes | Like any other call of the campaign's SIP account, at its plan's rates. See [Price calculation](price-calculation.md) |
| Campaign fee | Once per number, on the first attempt, if a fee is set |

AI minutes are charged a few minutes **after** the call ends, because the length comes from the provider. So that the money is still there, the switch holds it first:

- A campaign dials a number only if the customer can pay for the first AI minute and the phone call with it.
- Before the agent answers, the switch works out how many minutes the customer can pay for, next to the phone call and all other live calls. It holds the price of those minutes, up to **Max call length**, and ends the AI call 3 seconds before the last paid minute is over.
- When the call ends, only the used minutes and one spare minute stay held, until the charge is posted. The charge is never higher than the money held.
- Held money cannot be spent on anything else: buying a number or an eSIM, sending texts and AI plan fees see only the rest of the balance.
- If other calls hold the balance, the campaign waits. If the balance itself is used up, the campaign pauses.
- If the provider never reports a call, the money is free again about an hour after the call, or after a day when the provider's log cannot be read. The call is then not charged.

A prepaid balance does not go below zero because of campaign AI minutes, and a postpaid balance stays within the credit limit. A long **Max call length** holds much money: with 10 minutes at $0.10, each live call holds up to $1.00. Lower it if customers with small balances need many calls at once.

Calls that reach an agent without this switch, for example a test on the provider's own website, are charged in full afterwards.

## P1 Campaigns

A campaign calls a list of numbers. When the person answers, it either plays a message and waits for a key ("press 1"), or connects an AI agent.

### Create and start a campaign

1. Open **AI > P1 Campaigns** and click **New campaign**.
2. Give it a **Campaign name** and choose the **Owner (billed)**.
3. Choose **Answer with**: **IVR message (press 1)** or **AI agent**.
4. For a message, set the message and what happens on key 1 (see below). For an agent, pick the **AI agent**.
5. Choose a **Contact list**, paste numbers into **Add numbers**, or do both.
6. Choose **Dial as (SIP account)**. The calls use this account's plan, routes and caller ID.
7. Fill in **Caller ID (optional)** if this campaign needs another one. Set the speed, the attempts and the calling hours.
8. Click **Create campaign**. It is saved as a draft and nothing is called yet.
9. Click the campaign to open it, check it, and click **Start**.

Numbers from a contact list are copied into the campaign when it starts. Until then a campaign that has only a contact list shows no waiting numbers, and the small start button in its table row is grey. Open the campaign and use **Start** there.

Test first with a campaign that calls only your own phone.

### Message and keys

| Field | Notes |
|---|---|
| **Message** | **Text to speech (ElevenLabs)** or **Upload a recording (WAV)** |
| **Message text** | Up to 1,000 characters. Say what keys 1 and 9 do |
| **Recording (WAV)** | Up to 8 MB and 120 seconds. PCM, mu-law or A-law |
| **Then** (on key 1) | **Transfer to a phone number**, **Ring one of the owner's SIP accounts**, **Connect to an AI agent**, or **Nothing (thank and hang up)** |

This is not the [IVR](ivr.md) of an incoming number. It has its own message and keys.

Text to speech always needs a saved ElevenLabs key, also when Any Call is your AI provider. If you have no such key, upload a recording. In an opened campaign, **Preview voice** plays the message and **Make the voice again** records it anew.

After the message the switch waits 10 seconds for a key. Key 9 puts the number on the do-not-call list and hangs up. When key 1 transfers to a phone number, that second call is billed to the same SIP account.

### Speed, attempts and hours

| Field | Range | Default |
|---|---|---|
| **Calls per second** | 0.1 to 50, and never above the limit in AI Setup | 1 |
| **Max simultaneous calls** | 1 to 20. The limits in AI Setup and in the customer's AI plan also apply | 2 |
| **Attempts per number** | 1 to 5 | 1 |
| **Minutes between attempts** | 1 to 1440 | 30 |
| **Start at (optional)** | Date and time in the switch's [time zone](settings.md#time-zone) (your own computer's clock until you choose one). The campaign must still be started | Empty |
| **Calling hours from / to** | In the switch's [time zone](settings.md#time-zone) (the server's own clock until you choose one). Fill in both or neither. Hours over midnight work | Any hour |
| **Fee per number dialled** | Charged once per number | From AI Setup |

A phone rings for up to 45 seconds before the call counts as not answered.

### Control a campaign

| Button | What happens |
|---|---|
| **Start** / **Resume** | Dialling begins or continues |
| **Pause** | No new calls. Calls in progress finish |
| **Stop** | Dialling ends. Calls in progress finish. Numbers not called yet become **Cancelled**. To go on later, open the campaign and click **Start**: it puts them back in the queue |
| **Call again** | Puts numbers that were not answered, busy, failed or cancelled back in the queue. Not while running |
| **Add contacts** | Adds numbers. Duplicates are skipped. Numbers on the do-not-call list are added, but not dialled |
| **Edit**, **Delete** | Not while running |

Open a campaign to see each number. **Export all (CSV)**, **Export answered** and **Export failed** download the results.

| Result | Meaning |
|---|---|
| Answered | The person picked up |
| Pressed 1 | The person pressed 1 |
| Opted out (9) | The person pressed 9 and is now on the do-not-call list |
| No answer, Busy, Failed | Not reached |
| Do not call | The number was on the do-not-call list and was not dialled |
| Cancelled | The campaign was stopped before the number was called |
| Pending | Not called yet |

### Why a campaign does not start or stops

| What you see | What to do |
|---|---|
| "Add numbers or pick a contact list first." | The campaign has no numbers |
| "Every number has been called..." | Click **Call again** to retry the ones not reached |
| "Upload the message recording first." | Edit the campaign and add the WAV file |
| "The AI agent has no SIP address yet..." | Fill in the agent's **AI SIP address** |
| "The SIP account (or its customer) is not active." | Activate the SIP account and the customer |
| "Not enough balance. Top up, then start the campaign." | Refill the owner's balance |
| "Not enough balance. Top up, then start the campaign again." | The campaign paused itself. Refill, then click **Resume** |
| "Waiting: the balance is held for calls in progress." | Normal with a small balance. Dialling goes on when those calls end. Top up to call more at once |
| "The AI agent is switched off..." | Enable the agent, then click **Resume** |
| "Not enough money for an AI minute." on a number | The money ran out between dialling and answering. Top up |
| "Waiting for calling hours." | Normal. It continues when the hours begin |
| "Waiting: the Any Call API key is not active..." | Check **System > Settings > Default provider** |
| Many failed calls | Open **Reports > Failed Calls**. See [Problems with calls](troubleshooting-calls.md) |

## Do-not-call list

The second tab of **P1 Campaigns** is **Do-not-call list**.

- Add a number for one customer, or for every customer.
- A person who presses 9 is added to the list of the customer who called.
- The list is checked right before each number is dialled. A number on the list is not called and not charged.
- The list applies to campaigns. It does not block normal calls. For that, use the lists under **Security**. See [Security](security.md).

## Contact lists

1. Open **AI > Contact lists** and click **New list**.
2. Give it a **List name** and choose the **Owner (customer)**. It is required. Only this customer's campaigns can use the list, so pick the right owner.
3. Paste contacts, one per line, or click **Load CSV file**.

```
12125550101, Alice, Example Ltd, alice@example.com
12125550102, Bob
```

The first column is the number, the second the name. Other columns are kept as extra information. A list holds up to 100,000 numbers of 5 to 20 digits. Duplicates and lines without a number are skipped.

**Clear all** empties a list. Deleting a list does not change campaigns that already copied its numbers. Contacts you add later join a campaign the next time it is started.

## AI call log

**AI > AI call log** lists AI calls with minutes, the amount billed, the provider cost and the margin. Filter by agent, customer, direction and date. Click a call for its charges, its summary, and the recording and transcript.

- Calls appear a few minutes after they end. **Fetch from ElevenLabs now** collects them at once. It also collects the calls of Any Call agents.
- Recordings and transcripts are available only for ElevenLabs agents.

If you let agents record or transcribe calls, tell the people you call when the law asks for it.

## What customers see

If you allow it, customers have these pages in the portal: **AI plans**, **AI agents**, **Campaigns**, **AI call history** and **AI subscription**. They can only use their own SIP accounts, lists and agents.

- To hide all AI pages or the campaigns, use the two **Customers may...** settings in **AI Setup**. The pages leave the menu and cannot be used.
- To hide single pages, use **System > Settings > Customer portal**. See [Customer portal](customer-portal.md).

## Rules you must set yourself

| Topic | What the switch does | What you must do |
|---|---|---|
| Calling hours | Follows the hours you enter, in the switch's [time zone](settings.md#time-zone) (the server's own clock until you choose one), the same for every number | Set hours that are legal where the people live. Make one campaign per time zone |
| Consent | Nothing | Call only people you are allowed to call, and keep the proof |
| National do-not-call registers | Nothing | Check your list before you load it |
| Opt-out | Key 9 in press 1 campaigns | Say it in the message. For AI agents, add requests to stop by hand to the do-not-call list |
| Caller ID | Sends the caller ID you set | Use a number you have the right to use |

## Next

- [Any Call link](any-call-link.md)
- [Plans and rates](plans-and-rates.md)
- [Call records](call-records.md)
- [Customer portal](customer-portal.md)
