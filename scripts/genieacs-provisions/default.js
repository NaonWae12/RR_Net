// ============================================================
// Provision: default - Wildcard Auto-Fetch for ONT Telemetry, WAN, WiFi & Hosts
// Works across Huawei, ZTE, GM220-S, CMDC, FiberHome, VSOL, CDATA, and TR-181.
// ============================================================

const refreshAt = now - 3600000; // Refresh at most once per hour (and always on new/booting device)

// Check whether device uses TR-098 (InternetGatewayDevice) or TR-181 (Device)
const hasIGD = declare("InternetGatewayDevice.DeviceInfo", {path: refreshAt}).size > 0;

if (hasIGD) {
  // Core identity, uptime & periodic inform state
  declare("InternetGatewayDevice.DeviceInfo.*", {path: refreshAt, value: refreshAt});
  declare("InternetGatewayDevice.ManagementServer.PeriodicInformInterval", {value: refreshAt});

  // Discover all vendor optical nodes under WANDevice.1 (X_HW_*, X_ZTE*, X_CT-COM_*, X_CMCC_*, X_CU_*, etc.)
  // Also descend into nested optical containers such as X_CU_WANEPONInterfaceConfig.OpticalTransceiver.* without touching Stats.
  const wanChildren = declare("InternetGatewayDevice.WANDevice.1.*", {path: refreshAt});
  for (const obj of wanChildren) {
    const seg = obj.path.split(".").pop();
    if (!seg || seg === "WANConnectionDevice" || seg === "WANCommonInterfaceConfig") continue;
    declare(obj.path + ".*", {path: refreshAt, value: refreshAt});
    const nested = declare(obj.path + ".*", {path: refreshAt});
    for (const sub of nested) {
      const subName = sub.path.split(".").pop() || "";
      if (!sub.value && /optic|pon|transceiver|laser|sfp/i.test(subName)) {
        declare(sub.path + ".*", {path: refreshAt, value: refreshAt});
      }
    }
  }

  // Deep optical subtrees only when present on the device (avoids 9005 faults on other OEMs)
  if (declare("InternetGatewayDevice.WANDevice.1.X_HW_DEBUG", {path: refreshAt}).size > 0) {
    declare("InternetGatewayDevice.WANDevice.1.X_HW_DEBUG.SMP.OPTIC.*", {path: refreshAt, value: refreshAt});
  }
  if (declare("InternetGatewayDevice.WANDevice.1.X_CMCC_ONU", {path: refreshAt}).size > 0) {
    declare("InternetGatewayDevice.WANDevice.1.X_CMCC_ONU.PON.*", {path: refreshAt, value: refreshAt});
  }
  if (declare("InternetGatewayDevice.Optical", {path: refreshAt}).size > 0) {
    declare("InternetGatewayDevice.Optical.*.*", {path: refreshAt, value: refreshAt});
  }

  // All WAN Connection slots & instances (PPPoE, IPoE, Bridge)
  declare("InternetGatewayDevice.WANDevice.*.WANConnectionDevice.*.*.*", {path: refreshAt, value: refreshAt});

  // All WiFi SSIDs, security settings & passphrases
  declare("InternetGatewayDevice.LANDevice.*.WLANConfiguration.*.*", {path: refreshAt, value: refreshAt});
  declare("InternetGatewayDevice.LANDevice.*.WLANConfiguration.*.PreSharedKey.*.*", {path: refreshAt, value: refreshAt});

  // Connected LAN/WLAN hosts
  declare("InternetGatewayDevice.LANDevice.*.Hosts.Host.*.*", {path: refreshAt, value: refreshAt});
} else {
  // TR-181 fallback
  declare("Device.DeviceInfo.*", {path: refreshAt, value: refreshAt});
  declare("Device.ManagementServer.PeriodicInformInterval", {value: refreshAt});
  declare("Device.Optical.Interface.*.*", {path: refreshAt, value: refreshAt});
  declare("Device.WiFi.SSID.*.*", {path: refreshAt, value: refreshAt});
  declare("Device.WiFi.Radio.*.*", {path: refreshAt, value: refreshAt});
  declare("Device.WiFi.AccessPoint.*.*.*", {path: refreshAt, value: refreshAt});
  declare("Device.Hosts.Host.*.*", {path: refreshAt, value: refreshAt});
}

// Compute unified VirtualParameters from whichever vendor paths exist
declare("VirtualParameters.*", {value: refreshAt});
