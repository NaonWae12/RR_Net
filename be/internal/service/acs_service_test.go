package service

import (
	"math"
	"testing"
	"time"
)

func TestNormalizeDevice_GM220S_CTC(t *testing.T) {
	svc := &ACSService{}

	raw := map[string]interface{}{
		"_id": "508CF5-GM220%2DS-ZICGA6BCDA0A",
		"DeviceID": map[string]interface{}{
			"SerialNumber": map[string]interface{}{"_value": "ZICGA6BCDA0A"},
			"ProductClass": map[string]interface{}{"_value": "GM220-S"},
			"Manufacturer": map[string]interface{}{"_value": "ZICG"},
			"OUI":          map[string]interface{}{"_value": "508CF5"},
		},
		"InternetGatewayDevice": map[string]interface{}{
			"WANDevice": map[string]interface{}{
				"1": map[string]interface{}{
					"X_CT-COM_EponInterfaceConfig": map[string]interface{}{
						"RXPower":                map[string]interface{}{"_value": 148},
						"TXPower":                map[string]interface{}{"_value": 17538},
						"TransceiverTemperature": map[string]interface{}{"_value": 12371},
						"SupplyVottage":          map[string]interface{}{"_value": 32910},
					},
					"WANConnectionDevice": map[string]interface{}{
						"1": map[string]interface{}{
							"WANPPPConnection": map[string]interface{}{
								"1": map[string]interface{}{
									"ConnectionType":   map[string]interface{}{"_value": "PPPoE_Bridged"},
									"ConnectionStatus": map[string]interface{}{"_value": "Connected"},
									"ExternalIPAddress": map[string]interface{}{
										"_value": "0.0.0.0",
									},
									"MACAddress": map[string]interface{}{
										"_value": "00:00:00:00:00:00",
									},
									"Name": map[string]interface{}{"_value": "1_INTERNET_B_VID_0"},
								},
							},
						},
						"2": map[string]interface{}{
							"WANPPPConnection": map[string]interface{}{
								"1": map[string]interface{}{
									"ConnectionType":   map[string]interface{}{"_value": "IP_Routed"},
									"ConnectionStatus": map[string]interface{}{"_value": "Connected"},
									"ExternalIPAddress": map[string]interface{}{
										"_value": "192.168.10.14",
									},
									"MACAddress": map[string]interface{}{
										"_value": "50:8C:F5:BC:DA:0A",
									},
									"Username": map[string]interface{}{"_value": "tes"},
									"Name":     map[string]interface{}{"_value": "2_TR069_INTERNET_R_VID_0"},
								},
							},
						},
					},
				},
			},
		},
	}

	dev := svc.normalizeDevice(raw)

	if dev.IPAddress != "192.168.10.14" {
		t.Fatalf("expected IPAddress 192.168.10.14, got %q", dev.IPAddress)
	}
	if dev.MACAddress != "50:8C:F5:BC:DA:0A" {
		t.Fatalf("expected MACAddress 50:8C:F5:BC:DA:0A, got %q", dev.MACAddress)
	}
	if dev.WAN == nil || dev.WAN.Mode != "PPPoE" {
		t.Fatalf("expected primary WAN mode PPPoE, got %+v", dev.WAN)
	}
	if dev.RxPowerDBm == nil || math.Abs(*dev.RxPowerDBm-(-18.297)) > 0.05 {
		t.Fatalf("expected RxPowerDBm around -18.30, got %v", dev.RxPowerDBm)
	}
	if dev.TxPowerDBm == nil || math.Abs(*dev.TxPowerDBm-2.440) > 0.05 {
		t.Fatalf("expected TxPowerDBm around 2.44, got %v", dev.TxPowerDBm)
	}
	if dev.TemperatureCelsius == nil || math.Abs(*dev.TemperatureCelsius-48.324) > 0.05 {
		t.Fatalf("expected TemperatureCelsius around 48.32, got %v", dev.TemperatureCelsius)
	}
	if dev.VoltageVolts == nil || math.Abs(*dev.VoltageVolts-3.291) > 0.01 {
		t.Fatalf("expected VoltageVolts around 3.291, got %v", dev.VoltageVolts)
	}
}

func TestNormalizeDevice_H1s3_CMDC(t *testing.T) {
	svc := &ACSService{}

	raw := map[string]interface{}{
		"_id": "E0456D-H1s%2D3-CMDCB221B6B0",
		"DeviceID": map[string]interface{}{
			"SerialNumber": map[string]interface{}{"_value": "CMDCB221B6B0"},
			"ProductClass": map[string]interface{}{"_value": "H1s-3"},
			"Manufacturer": map[string]interface{}{"_value": "CMDC"},
			"OUI":          map[string]interface{}{"_value": "E0456D"},
		},
		"InternetGatewayDevice": map[string]interface{}{
			"WANDevice": map[string]interface{}{
				"1": map[string]interface{}{
					"X_CMCC_EponInterfaceConfig": map[string]interface{}{
						"RXPower":                map[string]interface{}{"_value": 670},
						"TXPower":                map[string]interface{}{"_value": 16440},
						"TransceiverTemperature": map[string]interface{}{"_value": 7878},
						"SupplyVottage":          map[string]interface{}{"_value": 32604},
					},
					"WANConnectionDevice": map[string]interface{}{
						"1": map[string]interface{}{
							"WANPPPConnection": map[string]interface{}{
								"1": map[string]interface{}{
									"ConnectionType":    map[string]interface{}{"_value": "PPPoE_Routed"},
									"ConnectionStatus":  map[string]interface{}{"_value": "Connected"},
									"ExternalIPAddress": map[string]interface{}{"_value": "192.168.10.18"},
									"MACAddress":        map[string]interface{}{"_value": "E0:45:6D:69:35:33"},
									"Username":          map[string]interface{}{"_value": "iwenk"},
									"NATEnabled":        map[string]interface{}{"_value": true},
									"X_CMCC_ServiceList": map[string]interface{}{"_value": "INTERNET,TR069"},
									"X_CMCC_VLANIDMark":  map[string]interface{}{"_value": 0},
									"Name":              map[string]interface{}{"_value": "1_TR069_INTERNET_R_VID_"},
								},
								"2": map[string]interface{}{
									"ConnectionType":    map[string]interface{}{"_value": "PPPoE_Bridged"},
									"ConnectionStatus":  map[string]interface{}{"_value": "Connected"},
									"ExternalIPAddress": map[string]interface{}{"_value": ""},
									"MACAddress":        map[string]interface{}{"_value": "E0:45:6D:69:35:34"},
									"Username":          map[string]interface{}{"_value": " "},
									"NATEnabled":        map[string]interface{}{"_value": true},
									"X_CMCC_ServiceList": map[string]interface{}{"_value": "INTERNET"},
									"X_CMCC_VLANIDMark":  map[string]interface{}{"_value": 0},
									"Name":              map[string]interface{}{"_value": "2_INTERNET_B_VID_"},
								},
							},
						},
					},
				},
			},
		},
	}

	dev := svc.normalizeDevice(raw)

	if dev.IPAddress != "192.168.10.18" {
		t.Fatalf("expected IPAddress 192.168.10.18, got %q", dev.IPAddress)
	}
	if len(dev.WANList) != 2 {
		t.Fatalf("expected 2 WAN entries (PPPoE + Bridge), got %d: %+v", len(dev.WANList), dev.WANList)
	}
	if dev.WANList[0].Mode != "PPPoE" || !dev.WANList[0].NATEnabled {
		t.Fatalf("expected WAN #1 PPPoE with NATEnabled=true, got %+v", dev.WANList[0])
	}
	if dev.WANList[1].Mode != "Bridge" || dev.WANList[1].Index != 2 {
		t.Fatalf("expected WAN #2 Bridge with Index 2, got %+v", dev.WANList[1])
	}
	if dev.RxPowerDBm == nil || math.Abs(*dev.RxPowerDBm-(-11.739)) > 0.05 {
		t.Fatalf("expected RxPowerDBm around -11.74, got %v", dev.RxPowerDBm)
	}
	if dev.TxPowerDBm == nil || math.Abs(*dev.TxPowerDBm-2.159) > 0.05 {
		t.Fatalf("expected TxPowerDBm around 2.16, got %v", dev.TxPowerDBm)
	}
	if dev.TemperatureCelsius == nil || math.Abs(*dev.TemperatureCelsius-30.773) > 0.05 {
		t.Fatalf("expected TemperatureCelsius around 30.77, got %v", dev.TemperatureCelsius)
	}
	if dev.VoltageVolts == nil || math.Abs(*dev.VoltageVolts-3.2604) > 0.01 {
		t.Fatalf("expected VoltageVolts around 3.26, got %v", dev.VoltageVolts)
	}
}

func TestNormalizeDevice_UnknownVendor_DynamicScanner(t *testing.T) {
	svc := &ACSService{}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	raw := map[string]interface{}{
		"_id":         "AABBCC-V2802W-VSOL12345678",
		"_lastInform": now,
		"DeviceID": map[string]interface{}{
			"SerialNumber": map[string]interface{}{"_value": "VSOL12345678"},
			"ProductClass": map[string]interface{}{"_value": "V2802W"},
			"Manufacturer": map[string]interface{}{"_value": "VSOL"},
			"OUI":          map[string]interface{}{"_value": "AABBCC"},
		},
		"InternetGatewayDevice": map[string]interface{}{
			"WANDevice": map[string]interface{}{
				"1": map[string]interface{}{
					// Unknown custom subtree not in explicit vendor lists
					"X_VSOL_CustomPON": map[string]interface{}{
						"RXPowerHighThreshold": map[string]interface{}{"_value": "-3.0"},
						"OpticRxPower":         map[string]interface{}{"_value": "-21.45"},
						"OpticTxPower":         map[string]interface{}{"_value": "2.10"},
						"OpticTemperature":     map[string]interface{}{"_value": "41.5"},
						"OpticVoltage":         map[string]interface{}{"_value": "3310"},
					},
					"WANConnectionDevice": map[string]interface{}{
						// Slot > 4 should be discovered dynamically
						"5": map[string]interface{}{
							"WANPPPConnection": map[string]interface{}{
								"2": map[string]interface{}{
									"ConnectionType":    map[string]interface{}{"_value": "IP_Routed"},
									"ConnectionStatus":  map[string]interface{}{"_value": "Connected"},
									"ExternalIPAddress": map[string]interface{}{"_value": "10.20.30.40"},
									"Username":          map[string]interface{}{"_value": "vsol_user"},
									"Name":              map[string]interface{}{"_value": "5_INTERNET_R"},
								},
							},
						},
					},
				},
			},
			"LANDevice": map[string]interface{}{
				"1": map[string]interface{}{
					"WLANConfiguration": map[string]interface{}{
						// Index > 8 should be discovered dynamically
						"10": map[string]interface{}{
							"SSID":   map[string]interface{}{"_value": "VSOL_5G_Guest"},
							"Enable": map[string]interface{}{"_value": "1"},
						},
					},
				},
			},
		},
	}

	dev := svc.normalizeDevice(raw)

	if dev.RxPowerDBm == nil || math.Abs(*dev.RxPowerDBm-(-21.45)) > 0.01 {
		t.Fatalf("expected dynamic RxPowerDBm -21.45, got %v", dev.RxPowerDBm)
	}
	if dev.TxPowerDBm == nil || math.Abs(*dev.TxPowerDBm-2.10) > 0.01 {
		t.Fatalf("expected dynamic TxPowerDBm 2.10, got %v", dev.TxPowerDBm)
	}
	if dev.TemperatureCelsius == nil || math.Abs(*dev.TemperatureCelsius-41.5) > 0.01 {
		t.Fatalf("expected dynamic TemperatureCelsius 41.5, got %v", dev.TemperatureCelsius)
	}
	if dev.VoltageVolts == nil || math.Abs(*dev.VoltageVolts-3.31) > 0.01 {
		t.Fatalf("expected dynamic VoltageVolts 3.31, got %v", dev.VoltageVolts)
	}
	if len(dev.WANList) != 1 || dev.WANList[0].Username != "vsol_user" {
		t.Fatalf("expected dynamic WAN at slot 5 with username vsol_user, got %+v", dev.WANList)
	}
	if dev.SSID != "VSOL_5G_Guest" || len(dev.SSIDList) != 1 || dev.SSIDList[0].Index != 10 {
		t.Fatalf("expected dynamic SSID at index 10, got ssid=%q list=%+v", dev.SSID, dev.SSIDList)
	}
	if dev.TelemetryStatus != "ready" {
		t.Fatalf("expected TelemetryStatus ready, got %q (%q)", dev.TelemetryStatus, dev.TelemetryNote)
	}
}

func TestNormalizeDevice_VirtualParametersPriority(t *testing.T) {
	svc := &ACSService{}

	raw := map[string]interface{}{
		"_id":         "112233-ONT-VP001",
		"_lastInform": time.Now().UTC().Format(time.RFC3339Nano),
		"DeviceID": map[string]interface{}{
			"SerialNumber": map[string]interface{}{"_value": "VP001"},
		},
		"VirtualParameters": map[string]interface{}{
			"RXPower":       map[string]interface{}{"_value": "-16.25"},
			"TXPower":       map[string]interface{}{"_value": "2.80"},
			"Temperature":   map[string]interface{}{"_value": "39.0"},
			"SupplyVoltage": map[string]interface{}{"_value": "3.28"},
		},
		"InternetGatewayDevice": map[string]interface{}{
			"LANDevice": map[string]interface{}{
				"1": map[string]interface{}{
					"WLANConfiguration": map[string]interface{}{
						"1": map[string]interface{}{
							"SSID": map[string]interface{}{"_value": "VP_WiFi"},
						},
					},
				},
			},
			"WANDevice": map[string]interface{}{
				"1": map[string]interface{}{
					"X_CMCC_EponInterfaceConfig": map[string]interface{}{
						// Intentionally different from VirtualParameters to verify VirtualParameters priority
						"RXPower": map[string]interface{}{"_value": 100},
					},
				},
			},
		},
	}

	dev := svc.normalizeDevice(raw)

	if dev.RxPowerDBm == nil || math.Abs(*dev.RxPowerDBm-(-16.25)) > 0.01 {
		t.Fatalf("expected VirtualParameters RxPower -16.25, got %v", dev.RxPowerDBm)
	}
	if dev.TxPowerDBm == nil || math.Abs(*dev.TxPowerDBm-2.80) > 0.01 {
		t.Fatalf("expected VirtualParameters TxPower 2.80, got %v", dev.TxPowerDBm)
	}
	if dev.TemperatureCelsius == nil || math.Abs(*dev.TemperatureCelsius-39.0) > 0.01 {
		t.Fatalf("expected VirtualParameters Temperature 39.0, got %v", dev.TemperatureCelsius)
	}
	if dev.VoltageVolts == nil || math.Abs(*dev.VoltageVolts-3.28) > 0.01 {
		t.Fatalf("expected VirtualParameters SupplyVoltage 3.28, got %v", dev.VoltageVolts)
	}
	if dev.TelemetryStatus != "ready" {
		t.Fatalf("expected TelemetryStatus ready, got %q", dev.TelemetryStatus)
	}
}

func TestNormalizeDevice_TelemetryStatusStates(t *testing.T) {
	svc := &ACSService{}
	now := time.Now().UTC().Format(time.RFC3339Nano)

	// 1. Freshly online device without WANDevice optical or WLAN trees yet -> syncing
	syncingRaw := map[string]interface{}{
		"_id":         "112233-NEW-SYNC01",
		"_lastInform": now,
		"DeviceID": map[string]interface{}{
			"SerialNumber": map[string]interface{}{"_value": "SYNC01"},
		},
	}
	syncingDev := svc.normalizeDevice(syncingRaw)
	if syncingDev.TelemetryStatus != "syncing" {
		t.Fatalf("expected TelemetryStatus syncing, got %q", syncingDev.TelemetryStatus)
	}

	// 2. Freshly online device where only shallow X_* parent node arrived so far -> stays syncing within 120s window
	shallowRaw := map[string]interface{}{
		"_id":         "112233-ROUT-SHALLOW01",
		"_lastInform": now,
		"DeviceID": map[string]interface{}{
			"SerialNumber": map[string]interface{}{"_value": "SHALLOW01"},
		},
		"InternetGatewayDevice": map[string]interface{}{
			"WANDevice": map[string]interface{}{
				"1": map[string]interface{}{
					"X_CU_WANEPONInterfaceConfig": map[string]interface{}{
						"Status": map[string]interface{}{"_value": "Up"},
					},
				},
			},
		},
	}
	shallowDev := svc.normalizeDevice(shallowRaw)
	if shallowDev.TelemetryStatus != "syncing" {
		t.Fatalf("expected shallow optical node within 120s grace window to stay syncing, got %q", shallowDev.TelemetryStatus)
	}

	// 3. Offline device before initial sync -> offline_unsynced
	offlineRaw := map[string]interface{}{
		"_id": "112233-OFF-01",
		"DeviceID": map[string]interface{}{
			"SerialNumber": map[string]interface{}{"_value": "OFF01"},
		},
	}
	offlineDev := svc.normalizeDevice(offlineRaw)
	if offlineDev.TelemetryStatus != "offline_unsynced" {
		t.Fatalf("expected TelemetryStatus offline_unsynced, got %q", offlineDev.TelemetryStatus)
	}

	// 4. Online device past 120s sync grace window without optical data -> settles to unsupported (anti-loop)
	threeMinsAgo := time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339Nano)
	timedOutRaw := map[string]interface{}{
		"_id":         "112233-OLD-TIMEOUT01",
		"_lastInform": now,
		"_registered": threeMinsAgo,
		"DeviceID": map[string]interface{}{
			"SerialNumber": map[string]interface{}{"_value": "TIMEOUT01"},
		},
	}
	timedOutDev := svc.normalizeDevice(timedOutRaw)
	if timedOutDev.TelemetryStatus != "unsupported" {
		t.Fatalf("expected timed-out device to settle to unsupported (no syncing loop), got %q", timedOutDev.TelemetryStatus)
	}

	// 5. Online bridge ONT with RXPower but no WiFi past 120s grace window -> settles to ready (anti-loop)
	bridgeTimedOutRaw := map[string]interface{}{
		"_id":         "112233-BRIDGE-01",
		"_lastInform": now,
		"_registered": threeMinsAgo,
		"DeviceID": map[string]interface{}{
			"SerialNumber": map[string]interface{}{"_value": "BRIDGE01"},
		},
		"VirtualParameters": map[string]interface{}{
			"RXPower": map[string]interface{}{"_value": "-19.50"},
		},
	}
	bridgeDev := svc.normalizeDevice(bridgeTimedOutRaw)
	if bridgeDev.TelemetryStatus != "ready" {
		t.Fatalf("expected WiFi-less bridge ONT past grace window to settle to ready, got %q", bridgeDev.TelemetryStatus)
	}
}

func TestNormalizeDevice_F460V9_ChinaUnicom(t *testing.T) {
	svc := &ACSService{}
	now := time.Now().UTC().Format(time.RFC3339Nano)

	raw := map[string]interface{}{
		"_id":         "DC7137-F460%20V9%2E0-ZTEEPA3N3E18242",
		"_lastInform": now,
		"DeviceID": map[string]interface{}{
			"SerialNumber": map[string]interface{}{"_value": "ZTEEPA3N3E18242"},
			"ProductClass": map[string]interface{}{"_value": "F460 V9.0"},
			"Manufacturer": map[string]interface{}{"_value": "ZTE"},
			"OUI":          map[string]interface{}{"_value": "DC7137"},
		},
		"InternetGatewayDevice": map[string]interface{}{
			"WANDevice": map[string]interface{}{
				"1": map[string]interface{}{
					"X_CU_WANEPONInterfaceConfig": map[string]interface{}{
						"Status": map[string]interface{}{"_value": "Up"},
						"OpticalTransceiver": map[string]interface{}{
							"RXPower":     map[string]interface{}{"_value": 6075},
							"TXPower":     map[string]interface{}{"_value": 15301},
							"Temperature": map[string]interface{}{"_value": 10681},
							"Vcc":         map[string]interface{}{"_value": 32600},
						},
					},
				},
			},
			"LANDevice": map[string]interface{}{
				"1": map[string]interface{}{
					"WLANConfiguration": map[string]interface{}{
						"1": map[string]interface{}{
							"SSID":   map[string]interface{}{"_value": "CU_F460V9"},
							"Enable": map[string]interface{}{"_value": "1"},
						},
					},
				},
			},
		},
	}

	dev := svc.normalizeDevice(raw)

	if dev.RxPowerDBm == nil || math.Abs(*dev.RxPowerDBm-(-2.16)) > 0.05 {
		t.Fatalf("expected RxPowerDBm around -2.16, got %v", dev.RxPowerDBm)
	}
	if dev.TxPowerDBm == nil || math.Abs(*dev.TxPowerDBm-1.85) > 0.05 {
		t.Fatalf("expected TxPowerDBm around 1.85, got %v", dev.TxPowerDBm)
	}
	if dev.TemperatureCelsius == nil || math.Abs(*dev.TemperatureCelsius-41.72) > 0.05 {
		t.Fatalf("expected TemperatureCelsius around 41.72, got %v", dev.TemperatureCelsius)
	}
	if dev.VoltageVolts == nil || math.Abs(*dev.VoltageVolts-3.26) > 0.01 {
		t.Fatalf("expected VoltageVolts around 3.26, got %v", dev.VoltageVolts)
	}
	if dev.TelemetryStatus != "ready" {
		t.Fatalf("expected TelemetryStatus ready, got %q", dev.TelemetryStatus)
	}
}
