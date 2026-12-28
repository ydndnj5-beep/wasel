import app.wasel.transfer.WaselClient;

/** Local-only guard proof: public hosts are rejected, LAN hosts pass,
 *  and a pairing carrying only a public host is refused at parse time
 *  (before any connection could be opened). */
public class LanGuardTest {
    public static void main(String[] args) throws Exception {
        String[] ok = {"192.168.1.5", "192.168.43.10", "192.168.42.129", "10.0.0.7",
                "172.16.0.2", "172.31.255.1", "169.254.10.20", "127.0.0.1"};
        String[] bad = {"8.8.8.8", "1.1.1.1", "172.32.0.1", "172.15.0.1",
                "192.169.1.1", "100.64.0.1", "203.0.113.9",
                "example.com", "192.168.1", "192.168.1.999", "", null};
        for (String h : ok) {
            if (!WaselClient.isPrivateLanHost(h)) throw new AssertionError("LAN host rejected: " + h);
        }
        for (String h : bad) {
            if (WaselClient.isPrivateLanHost(h)) throw new AssertionError("non-LAN host accepted: " + h);
        }
        // USB cable host (v1.6.1): tethering subnet is cable + LAN.
        if (!WaselClient.isCableHost("192.168.42.129")) throw new AssertionError("cable host not detected");
        if (WaselClient.isCableHost("192.168.1.5")) throw new AssertionError("wifi host misclassified as cable");
        if (WaselClient.isCableHost("8.8.8.8")) throw new AssertionError("public host misclassified as cable");
        // Public-only candidate list filters to empty -> pairing parse
        // refuses it (NON_LAN_ERROR) before any connection.
        if (!WaselClient.filterLanHosts(java.util.Arrays.asList("8.8.8.8", "example.com")).isEmpty()) {
            throw new AssertionError("public hosts survived filtering");
        }
        java.util.List<String> mixed = WaselClient.filterLanHosts(
                java.util.Arrays.asList("8.8.8.8", "192.168.1.5", "10.0.0.7", "192.168.1.5"));
        if (!mixed.equals(java.util.Arrays.asList("192.168.1.5", "10.0.0.7"))) {
            throw new AssertionError("mixed filtering wrong: " + mixed);
        }
        System.out.println("LAN_GUARD_OK");
    }
}
