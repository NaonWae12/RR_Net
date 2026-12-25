package service

import (
	"math"
	"testing"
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
