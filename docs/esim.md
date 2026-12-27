# eSIM

This page covers the **eSIM** menu: where your eSIMs come from, the packages you sell, prices, orders and refunds. The last part shows what the customer sees and how an eSIM is installed.

An eSIM here is a travel data package. The customer buys it in the portal, pays from the balance, and installs it by scanning a QR code.

## Two ways to sell eSIMs

| Way | How it works |
|---|---|
| Any Call | Packages and prices are loaded and refreshed for you. Every sale is bought from your Any Call balance |
| Your own supplier | You add a supplier and its packages. Codes come from a list you load, or from the supplier's API |

Selling is **off** until you turn it on. Use the **Turn on** button on **eSIM > Overview** or **eSIM > Packages**. **Turn off** stops all eSIM sales. The Any Call link also turns it on, the first time it loads packages and again after a refresh that had failed. If you want eSIM off for good while the link is in use, switch eSIM off in **System > Settings > Default provider** too.

## Sell Any Call eSIMs

1. Connect your Any Call API key in **System > Settings > Default provider** and leave eSIM switched on there. See [Any Call link](any-call-link.md).
2. Set **eSIM markup** in percent. The default is 30.
3. Click **Save and reprice**. This also starts a refresh. To refresh again later, click **Sync now**.
4. Open **eSIM > Packages** and check a few prices.
5. Keep money on your Any Call account. Each sale is paid from it.

`customer price = Any Call price + markup, rounded up to the cent`

Example: a package that costs $4.10 with 30 percent markup sells for $5.33.

Good to know:

- The list refreshes every day. A package that Any Call no longer offers is switched **Off** here.
- If you change the name, region or price of an Any Call package, the next refresh replaces it. Change the markup instead.
- If you set an Any Call package to **Off**, the next refresh puts it back **On sale**. You cannot stop a single Any Call package for good. To stop them all, switch eSIM off in **System > Settings > Default provider**.
- Packages that need a fixed start date are left out.
- Some packages carry the note "No refund once bought."

## Suppliers

Open **eSIM > Suppliers** to add your own.

| Field | Notes |
|---|---|
| **Name** | Your name for it |
| **Kind** | **Own stock**: you load activation codes yourself. **API**: the switch orders from the supplier |
| **Status** | **Active** or **Off**. Packages of a supplier that is off cannot be bought |

For the kind **API**, fill in these too, from your supplier's API guide:

| Field | What to enter |
|---|---|
| **Order address** | Where orders are sent |
| **Method**, **Body** | How the order is sent |
| **Body template** | May contain `{package}` and `{ref}`. Empty sends the package and a reference |
| **Key header**, **Key value** | Sign-in for the supplier. The key is never shown again. If you change the address, type the key again |
| **Other headers** | One per line, as `Name: value` |
| **Activation code in the answer** | Where the code is in the answer, for example `data.lpa` |
| **ICCID**, **Order id**, **QR picture address** in the answer | The same for these values |
| **Order status address** | Asked again when the code is not ready at once. Contains `{order_id}` |

A supplier with packages cannot be deleted.

## Packages

1. Open **eSIM > Packages** and add a package.
2. Fill in the fields and save.
3. For a supplier with own stock, open **Codes** and load the activation codes.

| Field | Notes |
|---|---|
| **Name** | What the customer buys |
| **Country or region** | Where it works |
| **Country codes** | See the note below |
| **Data in MB** | 1024 is 1 GB. Default 1024 |
| **Valid days** | Default 30 |
| **Supplier** | Where the eSIM comes from |
| **Supplier's package code** | The code your API supplier uses |
| **Your cost**, **Customer price** | Used for the sale and the profit figures |
| **Note for customers** | Shown with the package |
| **Status** | **On sale** or **Off** |

The filters show **On sale**, **Off**, **Own stock** and **Sold out**. A package with orders cannot be deleted. Set it to **Off** instead. Deleting a package also deletes the codes you loaded for it.

> **Your own packages and the shop page.** In this version the **Country codes** you type are not saved, and the portal shop sorts packages by country code. A package you make by hand is therefore shown to customers only if its **Country or region** begins with `Global`, in the **Global** tab. Any Call packages are not affected. After you add a package, sign in to the portal and check that it is there.

### Load your own codes

Each code is sold once.

- **Add code**: the **Activation code** must begin with `LPA:`, for example `LPA:1$smdp.example.com$ABC123`. The **ICCID** is optional.
- **Import**: a CSV with the columns `iccid,lpa`.

When the codes run out, the customer sees "This package is sold out. Try again later." and is not charged. **eSIM > Overview** shows how much own stock is left.

## What happens when a customer buys

1. The price is taken from the customer's balance.
2. Own stock: the oldest free code is given at once. API or Any Call: the order goes to the supplier at once.
3. The eSIM shows as **Ready** with its QR code.

If something goes wrong:

| Case | Result |
|---|---|
| The supplier does not answer or refuses | The order is **Failed** and the money goes back |
| The supplier takes the order but has no code yet | The order is **Waiting**. The switch keeps asking |
| Still no code after 6 hours | The order is **Failed** and the money goes back |
| The package or the supplier is off | "This package is not for sale now." No charge |

## Orders

**eSIM > Orders** lists every sale. Filter by **Ready**, **Waiting**, **Failed** and **Refunded**. Click an order to see the QR code, the activation code and the supplier's order number. You can send the code to a customer who cannot open the portal. Treat it like a ticket: whoever scans it first has the eSIM.

### Refund an order

1. Open the order and click **Refund...**, or choose it in the menu of the row.
2. Enter a **Reason**. It is required. The customer sees it in the wallet.

Only orders that are ready or waiting can be refunded. The money goes back to the balance on your switch. The refund does **not** cancel the eSIM at the supplier, and you do not get your own cost back by itself. A code from your own stock is marked as used up and is not sold again.

Before you refund, ask if the customer already installed the eSIM.

## Overview

The tiles show eSIMs sold, revenue and profit for 30 days, active eSIMs, orders waiting for a code, failed orders and own stock left. Below are revenue by day and the best sellers.

## What customers see

The portal page **eSIM** has two tabs.

**Buy eSIM**

- Search, or browse **Countries**, **Regions** and **Global**.
- Sort by **Cheapest**, **Most data** or **Longest**.
- Click **Buy** and confirm. The price is taken from the balance.

**My eSIMs**

- Shows each eSIM as Ready, Preparing, Failed or Refunded.
- **Install** opens the QR code, steps for iPhone and Android, and the values to type by hand: the activation code, the SM-DP+ address and the matching code.

Tips to give your customers:

- Check first that the phone supports eSIM and is not locked to a network.
- Install it over Wi-Fi before the trip.
- Install it on the right phone. Most eSIMs can be installed only once.
- Turn on data roaming for the eSIM after arrival.

## Problems and answers

| What you see | What to do |
|---|---|
| Customer has no eSIM page | Turn eSIM selling on, and check **System > Settings > Customer portal** |
| Shop is empty | No package is on sale, or your own packages do not begin with `Global` |
| Orders with Any Call fail | Check your Any Call balance and the key in **System > Settings > Default provider** |
| Order stays on Waiting | The supplier has not given the code. It is refunded by itself after 6 hours |
| My price went back to the old one | It is an Any Call package. Change the markup |
| A package I set to **Off** is on sale again | It is an Any Call package. The daily refresh puts it back |
| "This package is sold out." | Load more codes for the package |

## Next

- [Any Call link](any-call-link.md)
- [Customer portal](customer-portal.md)
- [Billing](billing.md)
