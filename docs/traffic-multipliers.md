# Traffic multipliers in Add Tunnel

The badge next to the core identifies the source of the number. Add and Edit use the same calculation for Direct and Reverse.

- **RX** measures incoming IP bytes from the other server per useful download byte in the Türkiye–Finland IPv4 test, using Turbo where available. It excludes traffic from the end user into the server. It cannot predict how much a provider will charge.
- **Plan** compares the provider's recorded usage with the tunnel's download counter. A saved comparison takes precedence for that exact transport, direction and encapsulation in this browser on this panel. The details retain the IP test. Other routes, traffic mixes and presets can produce different results.
- **—** means no usable measurement. A transport never borrows a number from a similarly named transport on a different core.

## Compare a download-only plan

1. Select the transport and open **Compare plan usage**. For an existing tunnel, open Edit on Iran. Choose **Start and end**.
2. Record the provider's used volume and the tunnel's ↓ counter at the start and end of the same interval. In Edit, **Use live** copies the selected tunnel's download counter from the panel in GiB. Switching to a replacement transport disables that shortcut. Keep other host traffic idle and allow for the provider's meter delay. Never mix billing periods or use an interval across a counter reset.
3. Choose **GB as billed** to compare the displayed plan units with the downloaded GiB. The historical BackPack card labels binary units GB and TB. Multiply the card's TB by 1024 to enter GiB. If the provider confirms decimal GB, binary GiB or raw bytes, select that unit for a byte-for-byte comparison.
4. Review the result, then choose **Save ratio**. The browser keeps only the ratio, unit choice and whether it is a totals comparison. **Clear ratio** restores the RX badge. Nothing in this form changes a tunnel or sends the readings to a server.

The interval result divides the increase in plan usage by the increase in downloaded GiB. With decimal GB selected, the numerator is multiplied by `10^9 / 2^30` first. The panel never adds the tunnel's upload to the denominator. A server may also receive user requests and other inbound traffic when outgoing traffic is free. The plan meter covers the whole server. Even with correct units, this comparison cannot isolate one tunnel on a busy server.

**Totals only** is a rough comparison marked ≈. It is meaningful only if both counters started together. Tunnel counters may survive restarts and restores. Two positive endpoint readings with a common time window give a better comparison.

**Load readings** previews a local JSON file up to 4 KiB. Choose the matching transport and profile first. These synthetic readings represent 130 plan units for 100 downloaded GiB.

```json
{"key":"reverse/ws","unit":"billed","snapshot":false,"startUsed":"210","endUsed":"340","startDown":"180","endDown":"280"}
```

The key is the exact ID in [the reference table](../internal/webui/panel/js/lib/traffic-samples.js). Units are `billed`, `GB`, `GiB` or `bytes`. Set `snapshot` to true for totals only and omit the two start values.

## Reproducing RX and the IP test

For each mode, [incoming samples](../internal/webui/panel/js/lib/traffic-received.js) use the received component of the original captures. The stream denominator is 786,432 download bytes. In UDP echo, the reply carries 393,216 useful bytes. Divide the median received bytes by that directional denominator. RX excludes TX and omits the upload test. The panel marks RX with ≈ when the maximum exceeds the minimum by more than 15%.

The **RX + TX** detail retains the earlier inter-server overhead test. It includes acknowledgements, headers, retransmissions, padding and control traffic inside the sampling window. It excludes the access network, Ethernet framing and the initial tunnel setup. Opening the wizard never initiates a test.

### Reading the RX + TX details

- Upload runs from Türkiye to Finland. Download runs in the opposite direction. Both include IP bytes in **both** directions at the Türkiye interface, counted once.
- For a stream, take the median upload and median download separately and average the two with equal weight. For UDP echo, divide by the combined request and reply payload and report the median round trip.
- The panel rounds only the displayed result to two decimals. An ≈ indicates that the largest reading in at least one series exceeded its minimum by more than 15%. Select that transport to see the number of trials.
- A dash means no verified measurement for that exact mode. A similarly named transport on a different core, a different direction, or a different encapsulation cannot supply it.
- Packet sizes, latency, loss, tuning, load, MTU and core versions can change the ratio. Small requests and long idle periods can cost proportionally more. The reference does not predict custom settings.

## Measurement procedure

1. Start the actual pair with the Connection Test harness and require a verified echo. Use an otherwise idle path between the two endpoints. Keep the traffic generation for different modes serial.
2. Count outer IP lengths on one endpoint, filtering to the other endpoint. Exclude SSH and test coordination. Account for packet segmentation using the kernel's offload metadata. Check for background traffic before transferring data.
3. For streams, warm the connection with 16 KiB in each direction. Send 768 KiB of random payload per direction per trial. Check SHA-256 at the receiver. For UDP echo, send 384 random 1 KiB datagrams per trial and require all distinct echoes. Both methods have a 786,432 byte useful denominator per sample. Include a 95 ms drain window.
4. Collect three complete trials per series. Discard incomplete deliveries, capture drops and unresolved offload sizes. Recheck noisy or failed cases individually. Keep each fully captured upload/download pair or complete UDP round trip, including outliers. Publish a number only with at least three valid trials per series.
5. Store only byte counts in the two sample modules, keyed by direction and the Connection Test identifier. Verify the Add Tunnel mapping and the calculation with [traffic.test.js](../internal/webui/paneltest/traffic.test.js). Update the reference when the underlying transport or measurement changes.

## Reference run from v2.0.63

The Add Tunnel grids contain 103 Direct and 92 Reverse choices. The reference covers 100 Direct and 89 Reverse choices, with 208 measured modes including variants and standalone tests. The raw series also cover additional encapsulations of EasyTier, DaggerConnect TUN and Backhaul TUN / IPX, plus xDi FEC and striped TCP Mux. Direct SNI is a separate Connection Test entry.

- In group runs, only one transport sent test data at a time. If more than 4,200 IP bytes crossed the link during the 150 ms idle check, the group reading was discarded and that transport was run alone. Background traffic generated by the isolated transport itself, such as padding, is included. This can make the result sensitive to the test duration.
- Backhaul TUN / TCP stalled on bulk downloads. Its result uses 1 KiB writes separated by 2 ms and is marked **Paced**. It describes that workload only.
- EZTunnel TCP (IPv6) in both directions and DaggerConnect DC6 require IPv6, which was unavailable at one endpoint. EZTunnel Mirage requires an additional authorized address. No results were substituted for these modes.
- PenguTunnel DNS reported a peer on both ends but never completed an application echo in either direction (60 seconds Reverse, 90 seconds Direct). A connected status alone cannot establish a traffic multiplier.
