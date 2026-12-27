# Problems with sound

This page helps when a call connects but you hear nothing, hear only one side, or hear bad sound. It also covers the microphone in the Web Dialer.

## How sound travels

A call has two parts. The signalling (SIP, port 5060) starts and ends the call. The sound (RTP) travels separately, on UDP ports 10000 to 20000. So a call can ring and be answered while no sound gets through.

On this switch, the sound always goes through the server. A phone never talks to the carrier directly. That gives you a simple way to search: the problem is either between the phone and the server, or between the server and the carrier.

## Find the side with the problem

1. Call from SIP account A to SIP account B of the same customer. This call uses no carrier.
2. If this call has no sound, the problem is on the side of the phones or the server.
3. If this call is fine, but calls to outside numbers have no sound, look at the carrier side.
4. Repeat the outside call from another network, for example a softphone on mobile data. If that works, the first phone's network is the cause.

You can also use **Listen** on **Overview > Live Calls** to hear which side is silent. Follow the rules of your country for listening to calls.

## No sound at all

| Cause | How to check | What to do |
|---|---|---|
| The audio ports are closed | Your hosting company's firewall, and `/etc/nftables.conf` on the server | Open UDP 10000 to 20000. This is the most common cause. See [Firewall](firewall.md) |
| The server announces a wrong address | The lines that start with `external_` in `/etc/asterisk/pjsip.conf` must show your public IP address | Usually after a move to a new address. See [Server tools](server-tools.md) |
| The phone uses a server name behind a web proxy | **SIP address for customers** in **System > Settings > General** | Use the IP address, or a name that points straight at the server |
| No common codec | The call fails with SIP code 488, or connects without sound | Use ulaw and alaw on both sides. See [Codecs](#codecs) |

## Sound in one direction only

The side that is **not heard** sends its sound to the wrong place, or a firewall drops it.

**You do not hear the person with the SIP phone, or they do not hear you:**

1. Open the SIP account on **Clients > SIP Users** and set **Behind NAT** to **Yes (most phones)**. The switch then sends the sound back to the address it really comes from, not to the private address that the phone announces.
2. Switch off **SIP ALG** in the router at the phone's site. This router function changes SIP messages and often breaks them.
3. If the phone has a STUN setting or a fixed "external address", switch it off and test again.
4. If a firewall at the site filters outgoing traffic, allow UDP to your server's ports 5060 and 10000 to 20000.
5. Restart the phone, so that it registers again.

**The problem is only with one carrier:**

1. Test the same number over another trunk.
2. Ask the carrier if they send the sound to your public IP address, and if they see your packets. Give them the time in UTC and both numbers.
3. Some carriers send sound from other addresses than their SIP address. The firewall of the switch accepts sound from any address. A firewall at your hosting company may not.

## The call ends after about 30 seconds

This is mostly a signalling problem that looks like a sound problem. One side does not get the last message of the call setup and gives up.

- Set **Behind NAT** to **Yes (most phones)** on the SIP account.
- Switch off SIP ALG in the router.
- Check that the server's public address is right, as described above.

If the call record says "Answered; cut at the money/time limit.", the cause is the customer's money or the time limit. See [Problems with calls](troubleshooting-calls.md).

## Incoming calls do not ring after some minutes

The router closes the way back to the phone when nothing is sent for a while.

- On the SIP account, set **Check phone every (seconds)** to 30. The switch then keeps the way open. The default 0 turns the check off.
- Or set a shorter registration time on the phone, for example 60 to 120 seconds.

## Choppy sound, echo and delay

| Sound | Usual cause | What to do |
|---|---|---|
| Choppy, words missing | Packet loss, often Wi-Fi or a full internet line | Use a network cable. Stop large uploads. Test from another network |
| Like a robot | Packets arrive unevenly | The same |
| Bad for everybody at the same time | The server is overloaded | Look at **CPU**, **Memory** and **Services** on **System > System Health** |
| Echo | The phone or headset of the other side | Use a headset. Lower the volume of the loudspeaker |
| Long delay | A long way to the server or carrier | Use a server closer to your customers |
| Bad with one carrier only | The carrier's route | Test another trunk, and tell the carrier |

## Codecs

A codec is the way sound is packed. Both sides must share at least one.

- New SIP accounts and trunks use **ulaw** and **alaw**. These work with nearly every phone and carrier. Keep them unless you have a reason to change.
- The panel also offers g729, g722, opus and gsm.
- The switch can convert between ulaw and alaw. For **g729** and **opus**, the installation has no converter. They work only if both the phone and the carrier use the same one. Otherwise the call fails or has no sound.
- The order counts: the first codec in the list is offered first. An empty list means ulaw and alaw.
- Calls from number providers and calls that go to a customer's IP address use ulaw and alaw only.

If a customer has little bandwidth, note that one call with ulaw or alaw needs about 90 kbit/s in each direction.

## Keypad tones do not work

The other side has a menu ("press 1") that does not react.

1. Set **Keypad tones (DTMF)** to **RFC 4733** on the SIP account, on the trunk and in the phone. This is the default.
2. If the carrier wants something else, set that on the trunk: **In audio**, **SIP INFO** or **Auto**.
3. **In audio** works only with ulaw or alaw.

## Web Dialer

The Web Dialer calls from the browser. It uses the panel's own HTTPS address for signalling, so no extra port is needed for that. The sound still uses UDP ports 10000 to 20000.

### The microphone

| Message | What to do |
|---|---|
| **Secure connection required.** The microphone only works when this page is opened over https. | Open the panel with `https://` |
| **No microphone available.** This browser cannot use a microphone. | Use a current version of Chrome, Edge, Firefox or Safari |
| **Microphone access required.** | Click **Allow microphone**, then allow it in the browser's question |
| **Microphone blocked.** | Click the icon left of the web address, allow the microphone for this site, then click **Try again** |
| The microphone was not allowed: … | The browser or the operating system refused. The rest of the text says why |

If the microphone is allowed and nobody hears you:

1. Check that you are not muted in the dialer.
2. Check in the operating system that the browser may use the microphone.
3. Check that the right microphone is chosen in the browser's site settings. A webcam or a disconnected headset is often the default.
4. Close other programs that use the microphone.

### The line

| You see | Meaning | What to do |
|---|---|---|
| **Registered** | Ready to call | |
| **Connecting…** and **Offline** in turn | The browser cannot reach the phone system. It tries again by itself | Reload the page. Check on **System > System Health** that Asterisk runs. If it does not, see [Panel problems](troubleshooting-panel.md) |
| **Not registered**: The phone system refused the line's password. | The browser line is out of date | Click **Reconnect** next to the account. It makes a new password for the browser line. The password of the SIP phone does not change |
| **Offline**: The connection to the phone system closed. | The network was interrupted, or a service restarted | Wait, or reload the page |
| **No active SIP account** | The customer has no active SIP account | Create or activate one |
| This SIP account or its customer is not active, so it cannot make calls. | | Activate both |
| This SIP account's username is longer than 36 characters, too long for the web dialer. | | Use an account with a shorter username |

Hold the mouse over **Not registered** or **Offline** to read the reason.

### The call

| Message | Meaning |
|---|---|
| The phone system refused the call. | A rule, money or an account that is not active. The call record has the reason |
| That number was not found. | No price or route, or a wrong number |
| No route to that number right now. | A limit was reached, or all carriers failed |
| The line is busy. | Busy |
| The phone system could not agree on audio with this browser. | Use a current browser |

The exact reason is on **Reports > CDR**. See [Problems with calls](troubleshooting-calls.md).

### Connected, but no sound in the browser

1. Try another network. Many company networks and some hotels block UDP. The Web Dialer then connects but has no sound.
2. Check the audio ports as described under [No sound at all](#no-sound-at-all).
3. Check that the loudspeaker is chosen and the tab is not muted.
4. Switch off a VPN or a privacy extension for a test.
5. If only some networks have the problem, a TURN server can help. This is a separate program that passes the sound on. Enter its address in **AI > AI Setup**, field **STUN / TURN servers**. There is no field for a username and password, so use it only with a server that needs none. On a server with its own public address, leave the field empty.

## Sound in recordings

A recording holds both sides in one track. If one side is missing there, it was missing on the server too: use the steps for one-way sound. If the recording is fine and a person heard nothing, the problem is between the server and that person.

## What to send when you ask for help

- the time of the call in UTC, and both numbers
- which side did not hear, and whether it is always or sometimes
- the model of the phone, and the kind of network
- the result of the four tests at the top of this page

## Next

- [Web Dialer](web-dialer.md)
- [SIP users](sip-users.md)
- [Firewall](firewall.md)
- [Problems with calls](troubleshooting-calls.md)
