# IVR and voicemail

An IVR is a voice menu that answers the calls of a phone number: it greets callers, lets them press a key and sends them to a phone, a queue, another number or voicemail. This page explains how to make one, every step it can have, and what a call through it costs. It is for staff and for customers.

## The parts

| Page | Staff panel | Customer portal |
|---|---|---|
| **IVR**, tab **IVRs** | The IVRs of all customers | The customer's own IVRs |
| **IVR**, tab **Recordings** | Sound files customers and staff uploaded | The customer's own files |
| **Voicemail** | Messages for all customers | The customer's own messages |

All of them are in the menu group **Numbers**. Staff need the same right as for the other number pages. With a right to view only, they can open and listen, but not change anything or make a test call.

An IVR belongs to one customer. It can use only the SIP accounts, recordings and other IVRs of that customer.

## Make an IVR

1. Open **Numbers > IVR** and click **New IVR**. Staff choose the **Customer** first.
2. Give it a **Name** and choose what to start with:

| Start with | What you get |
|---|---|
| **Menu** | Key 1 rings the customer's first active SIP account, key 2 takes a message. No key also leads to the message |
| **Office hours** | Rings the SIP account from Monday to Friday, 09:00 to 17:00, and takes a message at other times. Check the time zone: it starts with the switch's [time zone](settings.md#time-zone) or, when none is chosen, your browser's |
| **Empty** | A blank drawing |

3. Click **Create**. The drawing opens.
4. Click a step to change it. Fill in what the caller hears and where the call goes next.
5. Click **Test call** to try it. See [Test call](#test-call).
6. Click **Save**. If the button next to **Test call** shows problems, click it to see the list and go to each step.
7. The switch at the top right turns the IVR on. It can be turned on only when there are no problems.
8. Send the calls of a number to it. See [Send a number's calls to the IVR](#send-a-numbers-calls-to-the-ivr).

A new IVR is on from the start when nothing is missing. If the switch has no voice for texts, the texts of **Menu** and **Office hours** show as problems: choose a recording for each of them.

### The drawing

- Each box is a step. **Call starts here** marks the first one. To change it, open the menu of another step and choose **Start the call here**.
- Click the dot of a line to add the next step, or drag it to a step that is already there. You can also choose the next step from a list in the form of each step, so nothing has to be dragged.
- A line that leads nowhere ends the call.
- **Tidy up** puts the boxes in order. **Undo** and **Redo** work for every change until you leave the page.
- **List** shows the steps as a list. On a phone you always get the list.
- Changes that are not saved stay in the browser tab when the page is reloaded. The page asks before you leave with unsaved changes.
- If somebody else saved the same IVR in the meantime, you are asked which version to keep.

A saved change works at once for new calls. Callers who are already in the IVR go on in the old version.

## The steps

| Step | What it does | Where the call goes next |
|---|---|---|
| **Announcement** | Plays a message | On to the next step |
| **Menu keys** | Plays a message and waits for one key | A line for each key, for **Any other key**, **No key pressed** and **A wrong key** |
| **Office hours** | Looks at the clock | **When open** or **When closed** |
| **SIP account** | Rings one phone | **Nobody answered**, else the call ends after the talk |
| **Ring group** | Rings up to 20 phones together. The first to answer gets the call | The same |
| **Queue** | The caller waits with music until one of up to 20 phones is free | The same, also when the queue is full |
| **Forward** | Calls an outside phone number | The same |
| **Voicemail** | Takes a message | The call ends |
| **Other IVR** | Goes on at the first step of another IVR of the same customer, or of this one | |
| **Hang up** | Plays a message if there is one, and ends the call | |

An IVR can have up to 60 steps, and a customer up to 100 IVRs. Very long texts can fill an IVR earlier: one may take 64 KB, and all of a customer 1 MB. A step can have a name of up to 60 characters. It is shown in the drawing, in **Live Calls** and in the call record.

### Numbers you can set

| Step | Field | Range | Default |
|---|---|---|---|
| **Menu keys** | **Wait for a key (seconds)**, after the message | 1 to 30 | 5 |
| **Menu keys** | **Play it at most (times)** | 1 to 10 | 3 |
| **SIP account**, **Ring group** | **Ring for (seconds)** | 5 to 120 | 30 |
| **Forward** | **Ring for (seconds)**, for each carrier that is tried | 5 to 120 | 60 |
| **Queue** | **Longest wait (seconds)** | 10 to 3600 | 300 |
| **Queue** | **Ring each time (seconds)** | 5 to 60 | 20 |
| **Queue** | **Callers waiting at most** | 1 to 100 | 10 |
| **Voicemail** | **Longest message (seconds)** | 5 to 300 | 120 |

### Menu keys

- The keys are 0 to 9, * and #. Callers can press a key while the message still plays. In other steps, keys do nothing.
- A caller presses one key. Numbers with several digits, such as extensions, are not read.
- When no key or a wrong key was pressed, the message plays again until it was played as often as you set. Then the last try decides: no key goes to **No key pressed**, a wrong key to **A wrong key**.

### Office hours

- Choose the **Time zone** first. A new IVR from **Office hours** starts with the switch's [time zone](settings.md#time-zone) or, when none is chosen, your browser's. Summer time is followed by itself.
- Each day can have up to 6 opening times. A time that ends earlier than it starts goes on until the next day, for example 22:00 to 02:00. It belongs to the day on which it starts.
- Up to 100 dates can be added under **Closed on these dates**. The whole day counts as closed. Holidays do not repeat, so add them again each year.

### SIP account, ring group and queue

- Only active SIP accounts ring, and only while they are below their own limit of calls at once.
- **SIP account** and **Ring group** also ring a phone that is on a call, unless the account is at its limit.
- **Queue** never rings a phone that is on a call, also when the account may have more calls at once.
- A queue serves callers in the order in which they came. All free phones ring together for the first caller. If nobody answers, the caller hears music for 3 seconds and the phones ring again, until **Longest wait** is over.
- When several numbers lead to the same IVR, their callers wait in the same queue.
- The caller is not told their place in the queue and cannot leave it with a key.
- When SIP delivery is off for the number, these three steps count as **Nobody answered**. See [SIP delivery](numbers.md#sip-delivery).

### Forward

Write the number with its country code, for example 14155550100. The call uses the customer's prices and carriers, like a number that [forwards to a phone number](numbers.md#where-calls-go). If nobody answers, the caller goes on at **Nobody answered**, and that can be another forward.

- The customer's [number rules](customers.md#number-rules) and the areas their plan allows apply to forwards too. A number they refuse is not called, and the caller goes on at **Nobody answered**. The lists on **Security** are not used for forwards.
- One call can be forwarded 10 times at most. After that, a **Forward** step counts as **Nobody answered**.

## What callers hear

A step plays a text read by a computer voice, or a recording.

### Texts

Choose **Read a text** and write up to 1,000 characters. The voice is made when you save.

- This needs an ElevenLabs key and a **Default voice** from ElevenLabs on **AI > AI Setup**. See [AI calling](ai-calling.md#set-up-elevenlabs). Without them, use recordings.
- ElevenLabs bills the voices to the owner of the switch. The customer pays nothing for them. So there are limits: each customer can have up to 100 new texts with 10,000 characters read in 24 hours, and all customers together 100,000 characters. Staff change the last number on **AI > AI Setup**, **IVR texts read out a day (characters)**; 0 stops new voices.
- In the portal, a customer can have texts read once the account has a number, a balance or credit.
- A text is read only once and then kept. It keeps its voice when you choose another default voice later. To get the new voice, change the text a little.
- "The voice is still being made. Save again in a minute." means that the IVR is saved, but a text is not ready yet. The button **Save** then says **Save again**, also when nothing else changed. An IVR that was switched off because of this is not switched on by itself.

### Recordings

Upload files on the tab **Recordings**, or in the form of a step with **Upload a WAV file**.

- Only WAV files are read (PCM, mu-law or A-law), up to 8 MB and 2 minutes. Convert MP3 files first.
- A customer can keep up to 200 recordings.
- **Used by** shows which IVRs play a recording. A recording that is used cannot be deleted.

If a recording cannot be played during a call, the caller hears nothing there and the call goes on. The call record says so.

### Music in the queue

The music is the same for all queues on the switch. It comes with Asterisk. To use your own, put WAV files (8 kHz, mono, 16 bit) into `/var/lib/asterisk/moh` on the server and run `asterisk -rx "moh reload"`. Use only music you have the right to play.

## Test call

**Test call** walks through the drawing as it is on the screen, saved or not. It rings no phone and costs nothing.

1. Click **Test call**, then **Start the test call**.
2. Press the keys on the screen, or **Press nothing**.
3. When a phone rings, choose **Somebody answers** or **Nobody answers**.
4. To test your office hours, enter another **Time of the call**. It is read in the time zone of the first **Office hours** step.

Everybody who may see the IVR can use the test call, also staff who may not change it.

The test shows the texts but plays no sound. It does not check the balance, or whether a phone is connected and a forward can be reached. So call the number once from a real phone before you give it to customers.

## Send a number's calls to the IVR

| Who | Where |
|---|---|
| Staff | **Numbers > Inventory**, row menu **Forwarding…**, **Calls go to**: **IVR** |
| Customer | **Numbers > My Numbers**, **Forwarding**, **Calls go to**: **An IVR** |

Choose the IVR and save. An IVR marked **(not ready)** is switched off or has problems. It cannot be chosen, and neither can one that leads to such an IVR. Several numbers can use the same IVR.

**The failover number rings only when the IVR is switched off or missing**, before the call is answered. It does not ring when nobody answers inside the IVR. For that, add a **Forward** step at **Nobody answered**.

While a number uses the IVR:

- A change that leaves a problem is not saved, so callers do not get a broken menu. Without such a number, the IVR is saved but switched off. Solve the problems, then switch it on.
- You can still switch the IVR off. Calls then go to the failover number. Without one they are refused.
- An IVR that callers reach through a step **Other IVR** counts too. If you switch it off, the call ends at that step.
- The IVR cannot be deleted. The message names the numbers and the other IVRs that use it.
- When a SIP account that the IVR rings is deleted, the IVR stays on without that phone. It shows a problem, and you must solve it before you can save the next change.

## Voicemail

The **Voicemail** step plays your message and a beep, and records what the caller says. The recording ends with the # key, when the caller hangs up, after the longest time, or after 5 seconds of silence. Then the call ends. A message shorter than 2 seconds is thrown away.

On **Numbers > Voicemail** you can listen, download, mark a message as heard or new, and delete one or several. When the customer plays or downloads a message, it counts as heard. When staff listen, it stays new for the customer, also when they opened the customer's portal. Staff need the right to change **Numbers** to listen or download. Others see the list only.

### Notice by email

Enter an address in **Mail new messages to** in the step. An email then tells the caller, the number, the time and the length, and where to listen. **The message itself is not attached.** This needs a working [mail server](branding-and-mail.md#mail). If the mail fails, the switch tries 5 times in all, over 12 hours, and then writes a system event. The text of this email cannot be changed on **Email templates**.

### How long messages stay

- Messages are deleted after 90 days, **also when nobody has heard them**. Staff change this on **System > Recordings**, card **Retention policy**: 0 to 3650 days, 0 keeps them.
- A customer can keep 1,000 messages. Above that, the oldest heard ones are deleted. Messages nobody has heard are kept up to 1,200. After that, new ones are lost and **System > System Events** has a warning. The same happens when the messages of a customer are 10 hours long together.
- When the disk of the server is almost full, no message is recorded. The call record says so.
- Messages and recordings are in the database, so they are in every [backup](backup.md) too.

## What a call costs

The IVR answers the call itself. So the incoming minutes run **from the moment the IVR answers until the caller is gone**: during messages, in the queue, while phones ring, during the talk and in voicemail.

| Part of the call | What the customer pays |
|---|---|
| The whole time in the IVR | The number's price per minute, billed per second, and its connection fee once |
| **SIP account**, **Ring group**, **Queue** | Nothing more |
| **Forward** that is answered | Also a normal outgoing call: the customer's price for that number, for the talk time only |
| **Forward** that is not answered | Nothing more |

Your carrier normally charges you the incoming time in the same way.

Example: a number costs 0.01 per minute. A caller is in the IVR for 155 seconds, and 95 of them are talk with a forwarded number at 0.02 with steps of 60/60. The incoming part costs 0.025834 and the forward 0.04, together 0.065834.

A call through an IVR has the result **ANSWERED**, also when the caller reached nobody, because the IVR answered it. Keep this in mind when you read the answer rate. Staff open the call on **Reports > CDR** to see the way through the IVR: keys, steps, who answered. Of a very long way, the first 30 lines and the newest are kept. Customers see the calls and forwards in their call history, without this list. Each forward has its own second record.

### When the money runs out

- If the balance does not cover the start of the incoming call, it is refused with **NO CREDIT**, and the IVR does not answer.
- Money for the call is held while it runs, as for every call. The call ends when the money is used up, or after **Longest call (seconds)**. This can be in the middle of a message, a queue or a talk.
- A forward needs money for both parts of the call. If there is not enough, the number is not called and the caller goes on at **Nobody answered**.
- A postpaid customer can use the credit limit too.

A number with a price of 0 per minute and no connection fee also works without a balance. Only forwards then need money.

### When the switch restarts

- Callers who are listening to a message, waiting in a queue or leaving a message are disconnected. A message recorded so far is kept, and appears some minutes later.
- Callers who are talking to somebody stay connected.
- Each call still gets one record and one charge, for the time until it ended.

An [update](update.md) also restarts Asterisk, and that ends all calls. If Asterisk crashes, only the time that is certain is charged. See [Calls during a restart or a crash](call-records.md#calls-during-a-restart-or-a-crash).

## Hide it from customers

**IVR** and **Voicemail** have their own switches in **System > Settings > Customer portal**. When **IVR** is off, customers cannot open or change their IVRs, or choose one for a number. **Numbers that already use an IVR keep using it.** When **Voicemail** is off, messages are still recorded, and only staff can listen to them. The email then says "Ask us if you want to listen to it."

## What it cannot do

- Send a caller to an AI agent. There is no such step.
- Read files other than WAV.
- Attach the voicemail message to the email.
- Understand speech, or read more than one key at a time.
- Send a caller to an IP address. Use a SIP account.
- Record the talk. Incoming calls are not recorded, see [Recordings](call-records.md#recordings).

The **IVR message (press 1)** of campaigns is something else: it plays in calls that the switch makes. See [P1 Campaigns](ai-calling.md#p1-campaigns).

## Common problems

| Problem | Reason |
|---|---|
| "Texts cannot be read out …" | No ElevenLabs key or no default voice is set. Upload a recording instead |
| "Saved, but switched off because of the problems. …" | Solve the listed problems, then switch the IVR on |
| "Not saved: calls to … use this IVR, and it is not complete." | Solve the listed problems, then save again |
| "This recording is used by the IVRs …" | Choose another recording in those IVRs first |
| Callers hear a silence instead of the message | Open the call record. It says if a recording is missing or could not be played |
| A forward is not called | The call record says why: no price, no money, or the number rules or plan refuse the number |
| Phones do not ring | The SIP account is not active or not connected, is at its limit, or SIP delivery is off for the number |
| The call record says "The IVR of this number is missing or switched off." | Switch the IVR on, or choose another destination |
| No voicemail although somebody called | The caller hung up before the beep, or said less than 2 seconds |

## Next

- [Numbers](numbers.md)
- [Customer portal](customer-portal.md)
- [Price calculation](price-calculation.md)
- [Problems with calls](troubleshooting-calls.md)
