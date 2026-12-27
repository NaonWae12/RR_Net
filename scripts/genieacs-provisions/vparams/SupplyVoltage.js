// VirtualParameter: SupplyVoltage (Volts string, vendor-agnostic across TR-098 / TR-181)
function toVolts(raw) {
  let f = parseFloat(raw);
  if (isNaN(f)) return "";
  if (f > 10000) f = f / 10000;
  else if (f > 50) f = f / 1000;
  if (f < 0.5 || f > 15.0) return "";
  return f.toFixed(2);
}

let out = "";
const leaves = declare("InternetGatewayDevice.WANDevice.*.*.*", {value: 1});
for (const p of leaves) {
  if (!p.value || p.value[0] === undefined || p.value[0] === "") continue;
  const leaf = p.path.split(".").pop().toLowerCase();
  if (leaf === "supplyvoltage" || leaf === "supplyvottage" || leaf === "transceiversupplyvoltage" || leaf === "transceivervoltage" || leaf === "voltage") {
    out = toVolts(p.value[0]);
    if (out !== "") break;
  }
}

if (out === "") {
  const deep = declare("InternetGatewayDevice.WANDevice.*.X_HW_DEBUG.SMP.OPTIC.Voltage", {value: 1});
  if (deep.size && deep.value[0] !== undefined) out = toVolts(deep.value[0]);
}

if (out === "") {
  const tr181 = declare("Device.Optical.Interface.*.TransceiverSupplyVoltage", {value: 1});
  for (const p of tr181) {
    if (p.value && p.value[0] !== undefined && p.value[0] !== "") {
      out = toVolts(p.value[0]);
      if (out !== "") break;
    }
  }
}

return {writable: false, value: [out, "xsd:string"]};
