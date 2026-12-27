// VirtualParameter: RXPower (dBm string, vendor-agnostic across TR-098 / TR-181)
function toDbm(path, raw) {
  const f = parseFloat(raw);
  if (isNaN(f)) return "";
  if (
    path.indexOf("X_CT-COM_") !== -1 ||
    path.indexOf("X_CMCC_EponInterfaceConfig") !== -1 ||
    path.indexOf("X_CMCC_GponInterfaceConfig") !== -1 ||
    path.indexOf("X_CU_") !== -1
  ) {
    if (f <= 0) return "";
    return (10 * Math.log10(f * 0.0001)).toFixed(2);
  }
  if (path.indexOf(".X_") !== -1 && f > 5) {
    return (10 * Math.log10(f * 0.0001)).toFixed(2);
  }
  if (Math.abs(f) > 10000) return (f / 1000).toFixed(2);
  if (Math.abs(f) > 100) return (f / 100).toFixed(2);
  return f.toFixed(2);
}

let out = "";
for (const pattern of ["InternetGatewayDevice.WANDevice.*.*.*", "InternetGatewayDevice.WANDevice.*.*.*.*"]) {
  if (out !== "") break;
  const leaves = declare(pattern, {value: 1});
  for (const p of leaves) {
    if (!p.value || p.value[0] === undefined || p.value[0] === "") continue;
    const leaf = p.path.split(".").pop().toLowerCase();
    if (leaf === "rxpower" || leaf === "receivedopticalpower" || leaf === "receiveopticalpower" || leaf === "opticrxpower") {
      out = toDbm(p.path, p.value[0]);
      if (out !== "") break;
    }
  }
}

if (out === "") {
  const deep = declare("InternetGatewayDevice.WANDevice.*.X_HW_DEBUG.SMP.OPTIC.RxPower", {value: 1});
  if (deep.size && deep.value[0] !== undefined) out = toDbm(deep.path, deep.value[0]);
}

if (out === "") {
  const tr181 = declare("Device.Optical.Interface.*.RxPower", {value: 1});
  for (const p of tr181) {
    if (p.value && p.value[0] !== undefined && p.value[0] !== "") {
      out = toDbm(p.path, p.value[0]);
      if (out !== "") break;
    }
  }
}

return {writable: false, value: [out, "xsd:string"]};
