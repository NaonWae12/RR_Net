// ============================================================
// Provision: inform - Universal Inform Handler for GenieACS
// Configured for ERP_NET Dynamic Inform Interval Control
// ============================================================

// Device ID as username
const username = declare("DeviceID.ID", {value: 1}).value[0];

// Password fixed for a given device because Math.random is seeded by DeviceID
const password = Math.trunc(Math.random() * Number.MAX_SAFE_INTEGER).toString(36);

// Refresh at most once per day (millisecond timestamp compatible with GenieACS)
const daily = now - 86400000;

// TR-098 data model (skip PeriodicInformTime write to avoid cwmp.9002 on Huawei EG8141A5)
declare("InternetGatewayDevice.ManagementServer.ConnectionRequestUsername", {value: daily}, {value: username});
declare("InternetGatewayDevice.ManagementServer.ConnectionRequestPassword", {value: daily}, {value: password});
declare("InternetGatewayDevice.ManagementServer.PeriodicInformEnable", {value: daily}, {value: true});
declare("InternetGatewayDevice.ManagementServer.PeriodicInformInterval", {value: daily});

// TR-181 data model
declare("Device.ManagementServer.ConnectionRequestUsername", {value: daily}, {value: username});
declare("Device.ManagementServer.ConnectionRequestPassword", {value: daily}, {value: password});
declare("Device.ManagementServer.PeriodicInformEnable", {value: daily}, {value: true});
declare("Device.ManagementServer.PeriodicInformInterval", {value: daily});
