// ============================================================
// Provision: default - Auto-fetch ONT Telemetry, WAN, WiFi & Hosts
// Ensures optical RX/TX, temperature, supply voltage, SSIDs, and
// WAN state are populated automatically without manual refresh.
// ============================================================

const refreshAt = now - 3600000; // Refresh at most once per hour (and always on new/booting device)

// TR-098 Core Identity & Uptime
declare("InternetGatewayDevice.DeviceInfo.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.ManagementServer.PeriodicInformInterval", {value: refreshAt});

// Optical Power, Temperature, Voltage (Huawei, ZTE, China Telecom GM220-S, FiberHome, VSOL) & WAN Connections
declare("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_GponInterafceConfig.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_GponInterfaceConfig.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_HW_DEBUG.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_ZTE-FTTH_WANPONInterfaceConfig.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_ZTE_COM_WANPONInterfaceConfig.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_CT-COM_EponInterfaceConfig.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_CT-COM_GponInterfaceConfig.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_CT-COM_WANIndex", {value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_CMCC_EponInterfaceConfig.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_CMCC_GponInterfaceConfig.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_FH_PON.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.WANDevice.1.X_CMCC_ONU.*", {path: refreshAt, value: refreshAt});

// WiFi SSIDs, Security & Connected LAN/WLAN Hosts
declare("InternetGatewayDevice.LANDevice.1.WLANConfiguration.*", {path: refreshAt, value: refreshAt});
declare("InternetGatewayDevice.LANDevice.1.Hosts.*", {path: refreshAt, value: refreshAt});

// TR-181 Fallback (ignored automatically on TR-098 devices)
declare("Device.DeviceInfo.*", {path: refreshAt, value: refreshAt});
declare("Device.Optical.*", {path: refreshAt, value: refreshAt});
declare("Device.WiFi.*", {path: refreshAt, value: refreshAt});
declare("Device.Hosts.*", {path: refreshAt, value: refreshAt});
