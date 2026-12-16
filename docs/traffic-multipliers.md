# Traffic test and Add Tunnel multipliers

## Measure your own route

Open **Traffic test** next to **Connection test** on Iran. Run the same BackPack release on both servers. This tool uses temporary tunnels, with one active test transport at a time. It does not need your hosting account credentials.

1. Choose the address that Kharej can reach and select how Iran counts traffic. **Upload is free** counts received IP bytes. **Both count** includes sent and received bytes. **Download is free** counts sent bytes, including acknowledgements.
2. Select a performance preset and total useful download **per transport**. Quick is 100 MB, Normal is 500 MB and Accurate is 1 GB. Custom accepts 1–1,000 MB. The estimate uses decimal units. Selecting all modes can transfer many gigabytes. Start with one mode and a small sample. Actual usage includes headers, retransmissions, setup and warmup. UDP echo also sends an equal useful payload in the other direction.
3. Filter by direction, transport or core. Select the modes to compare and press **Start the test**. Keep the path quiet. Copy the private command once to Kharej. Keep its process running through cleanup. Both panels require root for network measurements. Connection test and Traffic test cannot overlap on this panel.
4. You can leave the tab and return while the panel is running. **Stop test** cancels the run. **Retry unfinished** skips completed modes, starts a new session and needs a fresh command on the same Kharej. Each valid row records its actual peer. Unapplied sessions live in panel memory until another test starts or the panel restarts.
5. **Apply results** saves only successful measurements to the Iran server. Add and Edit show the latest saved **Test** factor for the matching direction, transport and encapsulation. The detail identifies the tested route, date, preset and release. A new measurement replaces the previous one for that exact mode. Repeat after changing route, load or preset. No background test starts in the wizard.

## What the factor means

Each test first verifies an application echo. It splits the chosen download across three trials. TCP transfers random data and checks a SHA-256 digest for each trial. UDP verifies distinct random datagrams echoed through the tunnel. A missing reply or incomplete stream invalidates the run. The useful denominator always counts downloaded bytes, including for UDP. A test of 3 MB uses three 1 MB trials.

For each trial, divide counted IP bytes on Iran by the useful download. The displayed factor is the median of those three ratios. Useful and Counted in the results are totals, so their ratio can differ slightly from the median. A spread above 15% is marked ≈. For example, 1.30× means an estimated 1.30 GB of counted IP traffic per GB downloaded in this workload.

The Linux meter uses a packet socket on the selected Ethernet route. It filters by peer, excludes SSH and the test coordinators, and restricts measurements to the temporary port or GRE protocol where identified. It accounts for segmentation metadata. Packet drops, unresolved offload sizes, insufficient counters or a busy baseline prevent a result. A busy peer, a shared raw protocol or a helper using several flows can still introduce unrelated packets during a trial. Keep existing traffic to that peer idle. Some modes may require additional cores, addressing or system capabilities.

**Test** measures the inter-server path. It excludes access traffic between end users and Iran. It cannot read a provider's billing counters or predict their accounting policy. The manual **Compare plan usage** form has been retired. Browser-only comparisons are no longer consulted. **RX** remains the reference below when no test has been applied. **—** means no usable measurement.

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
