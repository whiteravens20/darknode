-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- The programs that take a run past the firewall and the proxy are called
-- FirewallBypass and ProxyBypass now. A run that bought one keeps it, under
-- the catalogue's new id.
UPDATE run_software SET software = 'firewall_bypass' WHERE software = 'firewall_opener';
UPDATE run_software SET software = 'proxy_bypass' WHERE software = 'proxy_opener';
