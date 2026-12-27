package service

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"rrnet/internal/domain/acs"
	"rrnet/internal/infra/genieacs"
	"rrnet/internal/repository"
)

type ACSService struct {
	client *genieacs.Client
	repo   *repository.ACSDeviceRepository
}

func NewACSService(client *genieacs.Client, repo *repository.ACSDeviceRepository) *ACSService {
	return &ACSService{client: client, repo: repo}
}

// ListDevices returns ONT devices registered to the current tenant.
func (s *ACSService) ListDevices(ctx context.Context, tenantID uuid.UUID) ([]genieacs.DeviceSummary, error) {
	if s.client == nil {
		return nil, fmt.Errorf("genieacs client not initialized")
	}

	// 1. Fetch raw devices from GenieACS (graceful fallback to DB if GenieACS is unreachable)
	rawDevices, err := s.client.ListRawDevices(ctx, "")
	if err != nil {
		log.Warn().Err(err).Msg("ACS: GenieACS unreachable, falling back to DB-only")
		rawDevices = nil
	}

	// 2. Auto-bind newly detected devices via WAN PPPoE username
	// If a modem connects and has an active PPPoE username matching a client in database,
	// automatically bind it to that tenant!
	if s.repo != nil {
		allRegistered, regErr := s.repo.GetAllRegisteredDeviceIDs(ctx)
		if regErr != nil {
			log.Warn().Err(regErr).Msg("ACS: failed to get registered device IDs for auto-bind")
			allRegistered = make(map[string]uuid.UUID)
		}
		for _, raw := range rawDevices {
			devID := getString(raw, "_id")
			if devID == "" {
				continue
			}
			if isNonONTDevice(s.normalizeDevice(raw)) {
				continue
			}

			// If device not yet registered to any tenant, check if it has a PPPoE username
			if _, exists := allRegistered[devID]; !exists {
				if pppoeUser := extractPPPoEUsername(raw); pppoeUser != "" {
					if mapping, err := s.repo.FindTenantByPPPoE(ctx, pppoeUser); err == nil && mapping != nil {
						normDev := s.normalizeDevice(raw)
						label := mapping.ClientName
						if label == "" {
							label = "PPPoE: " + pppoeUser
						}
						if bindErr := s.repo.Register(ctx, &acs.DeviceTenant{
							TenantID:     mapping.TenantID,
							DeviceID:     devID,
							SerialNumber: normDev.SerialNumber,
							Label:        label,
							ClientID:     &mapping.ClientID,
						}); bindErr != nil {
							log.Warn().Err(bindErr).Str("device", devID).Str("pppoe", pppoeUser).Msg("ACS: auto-bind PPPoE failed")
						}
					}
				}
			}
		}
	}

	// 3. Get tenant's registered devices from PostgreSQL
	var registered []*acs.DeviceTenant
	if s.repo != nil && tenantID != uuid.Nil {
		registered, err = s.repo.ListByTenant(ctx, tenantID)
		if err != nil {
			return nil, fmt.Errorf("gagal mengambil perangkat terdaftar tenant: %w", err)
		}
	}

	// If no devices registered in DB for this tenant, return empty list (strict multi-tenant isolation)
	if len(registered) == 0 {
		return []genieacs.DeviceSummary{}, nil
	}

	regMap := make(map[string]*acs.DeviceTenant)
	for _, r := range registered {
		regMap[r.DeviceID] = r
		if r.SerialNumber != "" {
			regMap[r.SerialNumber] = r
		}
	}

	matchedMap := make(map[string]bool)
	var devices []genieacs.DeviceSummary

	for _, raw := range rawDevices {
		dev := s.normalizeDevice(raw)
		if isNonONTDevice(dev) {
			continue
		}

		// Check if device belongs to this tenant
		reg, found := regMap[dev.ID]
		if !found && dev.SerialNumber != "" {
			reg, found = regMap[dev.SerialNumber]
		}

		if found {
			// Auto-sync device_id if registered using raw SN or outdated ID
			if reg.DeviceID != dev.ID && strings.Contains(dev.ID, "-") {
				if syncErr := s.repo.SyncDeviceID(ctx, reg.TenantID, reg.ID, dev.ID, dev.SerialNumber); syncErr != nil {
					log.Warn().Err(syncErr).Str("device", dev.ID).Msg("ACS: SyncDeviceID failed")
				}
				reg.DeviceID = dev.ID
			}

			// Dynamic threshold with idle protection & inform interval awareness
			isOnlineNow, _ := s.calculateDeviceOnlineStatus(dev, reg.InformInterval)

			currentStatus := "offline"
			if isOnlineNow {
				currentStatus = "online"
			}

			now := time.Now()
			// State-Change Only Write: ONLY update database if status actually transitioned!
			if currentStatus != reg.Status {
				if currentStatus == "online" {
					onlineAt := dev.LastInform
					if onlineAt.IsZero() {
						onlineAt = now
					}
					if err := s.repo.UpdateDeviceStatus(ctx, reg.TenantID, reg.ID, "online", &onlineAt, nil); err != nil {
						log.Warn().Err(err).Str("device", dev.ID).Msg("ACS: UpdateDeviceStatus(online) failed")
					}
					reg.Status = "online"
					reg.OnlineAt = &onlineAt
					reg.OfflineAt = nil
				} else {
					offlineAt := dev.LastInform
					if offlineAt.IsZero() {
						offlineAt = now
					}
					if err := s.repo.UpdateDeviceStatus(ctx, reg.TenantID, reg.ID, "offline", nil, &offlineAt); err != nil {
						log.Warn().Err(err).Str("device", dev.ID).Msg("ACS: UpdateDeviceStatus(offline) failed")
					}
					reg.Status = "offline"
					reg.OfflineAt = &offlineAt
				}
			} else if currentStatus == "online" && reg.OnlineAt == nil {
				// Initial boot initialization if null
				onlineAt := dev.LastInform
				if onlineAt.IsZero() {
					onlineAt = now
				}
				if err := s.repo.UpdateDeviceStatus(ctx, reg.TenantID, reg.ID, "online", &onlineAt, nil); err != nil {
					log.Warn().Err(err).Str("device", dev.ID).Msg("ACS: init UpdateDeviceStatus(online) failed")
				}
				reg.OnlineAt = &onlineAt
			} else if currentStatus == "offline" && reg.OfflineAt == nil && !dev.LastInform.IsZero() {
				offlineAt := dev.LastInform
				if err := s.repo.UpdateDeviceStatus(ctx, reg.TenantID, reg.ID, "offline", nil, &offlineAt); err != nil {
					log.Warn().Err(err).Str("device", dev.ID).Msg("ACS: init UpdateDeviceStatus(offline) failed")
				}
				reg.OfflineAt = &offlineAt
			}

			dev.Status = reg.Status
			dev.OnlineAt = reg.OnlineAt
			dev.OfflineAt = reg.OfflineAt
			// Preserve the actual interval reported by the modem; fallback to DB value only if unavailable.
			if dev.InformInterval <= 0 && reg.InformInterval > 0 {
				dev.InformInterval = reg.InformInterval
			}

			// Accurate Uptime calculated by Backend
			if dev.Status == "online" {
				if reg.OnlineAt != nil {
					dev.UptimeSeconds = int64(time.Since(*reg.OnlineAt).Seconds())
				} else if !dev.LastInform.IsZero() {
					dev.UptimeSeconds = int64(time.Since(dev.LastInform).Seconds())
				}
			} else {
				if reg.OfflineAt != nil {
					dev.UptimeSeconds = int64(time.Since(*reg.OfflineAt).Seconds())
				} else if !dev.LastInform.IsZero() {
					dev.UptimeSeconds = int64(time.Since(dev.LastInform).Seconds())
				} else {
					dev.UptimeSeconds = 0
				}
			}

			dev.Label = reg.Label
			dev.ClientID = reg.ClientID
			dev.ClientName = reg.ClientName
			if dev.WiFiPassword == "" || dev.WiFiPassword == "********" {
				dev.WiFiPassword = reg.WiFiPassword
			}
			if dev.SSID == "" && reg.WiFiSSID != "" {
				dev.SSID = reg.WiFiSSID
			}
			dev.WiFiUpdatedAt = reg.WiFiUpdatedAt
			dev.TelemetryStatus, dev.TelemetryNote = computeTelemetryStatus(raw, dev)
			devices = append(devices, dev)
			matchedMap[reg.DeviceID] = true
		}
	}

	// 4. For any device registered in DB but not currently active in GenieACS,
	// create an offline summary so the tenant sees their pre-registered/offline ONT
	for _, reg := range registered {
		if !matchedMap[reg.DeviceID] {
			var uptimeSec int64
			if reg.OfflineAt != nil {
				uptimeSec = int64(time.Since(*reg.OfflineAt).Seconds())
			}
			offlineDev := genieacs.DeviceSummary{
				ID:             reg.DeviceID,
				SerialNumber:   reg.SerialNumber,
				Status:         "offline",
				OnlineAt:       reg.OnlineAt,
				OfflineAt:      reg.OfflineAt,
				InformInterval: reg.InformInterval,
				UptimeSeconds:  uptimeSec,
				Label:          reg.Label,
				ClientID:       reg.ClientID,
				ClientName:     reg.ClientName,
				SSID:           reg.WiFiSSID,
				WiFiPassword:   reg.WiFiPassword,
				WiFiUpdatedAt:  reg.WiFiUpdatedAt,
			}
			offlineDev.TelemetryStatus, offlineDev.TelemetryNote = computeTelemetryStatus(nil, offlineDev)
			devices = append(devices, offlineDev)
		}
	}

	return devices, nil
}

// ListUnassignedDevices returns devices detected by GenieACS that haven't been registered by ANY tenant yet.
func (s *ACSService) ListUnassignedDevices(ctx context.Context, tenantID uuid.UUID) ([]genieacs.DeviceSummary, error) {
	if s.client == nil {
		return nil, fmt.Errorf("genieacs client not initialized")
	}

	registeredIDs := make(map[string]uuid.UUID)
	if s.repo != nil {
		var err error
		registeredIDs, err = s.repo.GetAllRegisteredDeviceIDs(ctx)
		if err != nil {
			return nil, fmt.Errorf("gagal mengambil data kepemilikan perangkat: %w", err)
		}
	}

	rawDevices, err := s.client.ListRawDevices(ctx, "")
	if err != nil {
		return []genieacs.DeviceSummary{}, nil
	}

	var unassigned []genieacs.DeviceSummary
	for _, raw := range rawDevices {
		dev := s.normalizeDevice(raw)
		if isNonONTDevice(dev) {
			continue
		}
		// If not registered by any tenant, include in unassigned list
		if _, exists := registeredIDs[dev.ID]; !exists {
			unassigned = append(unassigned, dev)
		}
	}

	return unassigned, nil
}

// ClaimDevice registers or claims an ONT device for the tenant.
func (s *ACSService) ClaimDevice(ctx context.Context, tenantID uuid.UUID, deviceID, serialNumber, label string, clientID *uuid.UUID) error {
	if s.repo == nil {
		return fmt.Errorf("repository not initialized")
	}
	if tenantID == uuid.Nil {
		return fmt.Errorf("tenant_id tidak valid")
	}
	deviceID = strings.TrimSpace(deviceID)
	serialNumber = strings.TrimSpace(serialNumber)
	if deviceID == "" && serialNumber == "" {
		return fmt.Errorf("Serial Number atau Device ID wajib diisi")
	}

	// If deviceID is empty but serialNumber is given, match against connected GenieACS devices
	if deviceID == "" && s.client != nil {
		rawDevices, _ := s.client.ListRawDevices(ctx, "")
		for _, raw := range rawDevices {
			norm := s.normalizeDevice(raw)
			if strings.EqualFold(norm.SerialNumber, serialNumber) || strings.EqualFold(norm.ID, serialNumber) {
				deviceID = norm.ID
				break
			}
		}
		if deviceID == "" {
			// Pre-provisioning: device not yet in GenieACS, use serialNumber as temporary ID
			deviceID = serialNumber
		}
	}

	// Auto-fill serial number if empty and device is in GenieACS
	if serialNumber == "" && s.client != nil {
		if raw, err := s.client.GetRawDevice(ctx, deviceID); err == nil {
			dev := s.normalizeDevice(raw)
			serialNumber = dev.SerialNumber
		}
	}

	return s.repo.Register(ctx, &acs.DeviceTenant{
		TenantID:     tenantID,
		DeviceID:     deviceID,
		SerialNumber: serialNumber,
		Label:        label,
		ClientID:     clientID,
	})
}

// UnclaimDevice unregisters a device from the tenant.
func (s *ACSService) UnclaimDevice(ctx context.Context, tenantID uuid.UUID, deviceID string) error {
	if s.repo == nil {
		return fmt.Errorf("repository not initialized")
	}
	if tenantID == uuid.Nil {
		return fmt.Errorf("tenant_id tidak valid")
	}
	return s.repo.Unregister(ctx, tenantID, deviceID)
}

// UpdateMetadata updates label, serial number, and client binding for a tenant's device.
func (s *ACSService) UpdateMetadata(ctx context.Context, tenantID uuid.UUID, deviceID string, serialNumber string, label string, clientID *uuid.UUID) error {
	if s.repo == nil {
		return fmt.Errorf("repository not initialized")
	}
	if tenantID == uuid.Nil {
		return fmt.Errorf("tenant_id tidak valid")
	}
	return s.repo.UpdateMetadata(ctx, tenantID, deviceID, serialNumber, label, clientID)
}

// GetDevice returns details of a single ONT device, verifying tenant ownership.
func (s *ACSService) GetDevice(ctx context.Context, tenantID uuid.UUID, deviceID string) (*genieacs.DeviceSummary, error) {
	var targetDevID = deviceID
	if s.repo != nil && tenantID != uuid.Nil {
		reg, err := s.repo.GetByDeviceID(ctx, deviceID)
		if err != nil {
			return nil, fmt.Errorf("perangkat tidak ditemukan atau belum terdaftar di tenant Anda")
		}
		if reg.TenantID != tenantID {
			return nil, fmt.Errorf("akses ditolak: perangkat ini milik tenant lain")
		}
		if reg.DeviceID != "" && strings.Contains(reg.DeviceID, "-") {
			targetDevID = reg.DeviceID
		}

		raw, err := s.client.GetRawDevice(ctx, targetDevID)
		if err != nil {
			var uptimeSec int64
			if reg.OfflineAt != nil {
				uptimeSec = int64(time.Since(*reg.OfflineAt).Seconds())
			}
			return &genieacs.DeviceSummary{
				ID:             reg.DeviceID,
				SerialNumber:   reg.SerialNumber,
				Status:         "offline",
				OnlineAt:       reg.OnlineAt,
				OfflineAt:      reg.OfflineAt,
				InformInterval: reg.InformInterval,
				UptimeSeconds:  uptimeSec,
				Label:          reg.Label,
				ClientID:       reg.ClientID,
				ClientName:     reg.ClientName,
				SSID:           reg.WiFiSSID,
				WiFiPassword:   reg.WiFiPassword,
				WiFiUpdatedAt:  reg.WiFiUpdatedAt,
			}, nil
		}

		dev := s.normalizeDevice(raw)

		// Dynamic threshold with idle protection & inform interval awareness
		isOnlineNow, _ := s.calculateDeviceOnlineStatus(dev, reg.InformInterval)

		currentStatus := "offline"
		if isOnlineNow {
			currentStatus = "online"
		}

		now := time.Now()
		if currentStatus != reg.Status {
			if currentStatus == "online" {
				onlineAt := dev.LastInform
				if onlineAt.IsZero() {
					onlineAt = now
				}
				if err := s.repo.UpdateDeviceStatus(ctx, reg.TenantID, reg.ID, "online", &onlineAt, nil); err != nil {
					log.Warn().Err(err).Str("device", dev.ID).Msg("ACS: GetDevice UpdateDeviceStatus(online) failed")
				}
				reg.Status = "online"
				reg.OnlineAt = &onlineAt
				reg.OfflineAt = nil
			} else {
				offlineAt := dev.LastInform
				if offlineAt.IsZero() {
					offlineAt = now
				}
				if err := s.repo.UpdateDeviceStatus(ctx, reg.TenantID, reg.ID, "offline", nil, &offlineAt); err != nil {
					log.Warn().Err(err).Str("device", dev.ID).Msg("ACS: GetDevice UpdateDeviceStatus(offline) failed")
				}
				reg.Status = "offline"
				reg.OfflineAt = &offlineAt
			}
		}

		dev.Status = reg.Status
		dev.OnlineAt = reg.OnlineAt
		dev.OfflineAt = reg.OfflineAt
		if dev.InformInterval <= 0 && reg.InformInterval > 0 {
			dev.InformInterval = reg.InformInterval
		}

		if dev.Status == "online" {
			if reg.OnlineAt != nil {
				dev.UptimeSeconds = int64(time.Since(*reg.OnlineAt).Seconds())
			} else if !dev.LastInform.IsZero() {
				dev.UptimeSeconds = int64(time.Since(dev.LastInform).Seconds())
			}
		} else {
			if reg.OfflineAt != nil {
				dev.UptimeSeconds = int64(time.Since(*reg.OfflineAt).Seconds())
			} else if !dev.LastInform.IsZero() {
				dev.UptimeSeconds = int64(time.Since(dev.LastInform).Seconds())
			} else {
				dev.UptimeSeconds = 0
			}
		}

		dev.Label = reg.Label
		dev.ClientID = reg.ClientID
		dev.ClientName = reg.ClientName
		if dev.WiFiPassword == "" || dev.WiFiPassword == "********" {
			dev.WiFiPassword = reg.WiFiPassword
		}
		if dev.SSID == "" && reg.WiFiSSID != "" {
			dev.SSID = reg.WiFiSSID
		}
		dev.WiFiUpdatedAt = reg.WiFiUpdatedAt
		dev.TelemetryStatus, dev.TelemetryNote = computeTelemetryStatus(raw, dev)
		return &dev, nil
	}

	raw, err := s.client.GetRawDevice(ctx, targetDevID)
	if err != nil {
		return nil, err
	}

	dev := s.normalizeDevice(raw)
	return &dev, nil
}

// Reboot triggers device restart after verifying tenant ownership.
func (s *ACSService) Reboot(ctx context.Context, tenantID uuid.UUID, deviceID string) error {
	var targetDevID = deviceID
	if s.repo != nil && tenantID != uuid.Nil {
		reg, err := s.repo.GetByDeviceID(ctx, deviceID)
		if err != nil || reg.TenantID != tenantID {
			return fmt.Errorf("akses ditolak: perangkat ini tidak terdaftar di tenant Anda")
		}
		if reg.DeviceID != "" && strings.Contains(reg.DeviceID, "-") {
			targetDevID = reg.DeviceID
		}
	}
	err := s.client.Reboot(ctx, targetDevID)
	if err == nil && s.client != nil {
		s.client.InvalidateCache()
	}
	return err
}

// SetWiFiPayload holds parameters for configuring WiFi on ONT.
type SetWiFiPayload struct {
	Slot         int    `json:"slot"`
	SSID         string `json:"ssid"`
	Password     string `json:"password"`
	SecurityMode string `json:"security_mode,omitempty"` // None, 11i, WPAand11i, Basic
	Encryption   string `json:"encryption,omitempty"`    // AESEncryption, TKIPandAESEncryption
	Enabled      *bool  `json:"enabled,omitempty"`       // On/Off WiFi
	Channel      *int   `json:"channel,omitempty"`       // 0 (Auto), 1-13
	TxPower      *int   `json:"tx_power,omitempty"`      // 20, 50, 75, 100
}

// SetWiFi configures WiFi SSID, Password, Security Mode, Channel, and Radio on ONT.
func (s *ACSService) SetWiFi(ctx context.Context, tenantID uuid.UUID, deviceID string, req SetWiFiPayload) error {
	slot := req.Slot
	if slot <= 0 {
		slot = 1
	}
	ssid := strings.TrimSpace(req.SSID)
	password := strings.TrimSpace(req.Password)
	if ssid == "" {
		return fmt.Errorf("nama SSID tidak boleh kosong")
	}

	secMode := req.SecurityMode
	if secMode == "" {
		if password == "" {
			secMode = "None"
		} else {
			secMode = "11i" // WPA2-PSK default
		}
	}

	if secMode != "None" && password != "" && len(password) < 8 {
		return fmt.Errorf("password WiFi minimal 8 karakter untuk mode keamanan %s", secMode)
	}

	var targetDevID = deviceID
	if s.repo != nil && tenantID != uuid.Nil {
		reg, err := s.repo.GetByDeviceID(ctx, deviceID)
		if err != nil || reg.TenantID != tenantID {
			return fmt.Errorf("akses ditolak: perangkat ini tidak terdaftar di tenant Anda")
		}
		if reg.DeviceID != "" && strings.Contains(reg.DeviceID, "-") {
			targetDevID = reg.DeviceID
		}
	}

	// Fetch raw device to detect supported WiFi parameter path
	raw, _ := s.client.GetRawDevice(ctx, targetDevID)

	isTR181 := raw != nil && (pathExistsInTree(raw, fmt.Sprintf("Device.WiFi.SSID.%d.SSID", slot)) || pathExistsInTree(raw, fmt.Sprintf("Device.WiFi.Radio.%d.Enable", slot)))
	directKeyPath := fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.KeyPassphrase", slot)
	hasDirectKey := raw != nil && pathExistsInTree(raw, directKeyPath)
	zteDirectKeyPath := fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.X_ZTE-COM_KeyPassphrase", slot)
	hasZteDirectKey := raw != nil && pathExistsInTree(raw, zteDirectKeyPath)

	var paramValues [][]interface{}
	if isTR181 {
		paramValues = append(paramValues, []interface{}{
			fmt.Sprintf("Device.WiFi.SSID.%d.SSID", slot), ssid, "xsd:string",
		})
		if req.Enabled != nil {
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("Device.WiFi.SSID.%d.Enable", slot), *req.Enabled, "xsd:boolean",
			})
		}
		if secMode == "None" {
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("Device.WiFi.AccessPoint.%d.Security.ModeEnabled", slot), "None", "xsd:string",
			})
		} else {
			modeStr := "WPA2-Personal"
			if secMode == "WPAand11i" {
				modeStr = "WPA-WPA2-Personal"
			}
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("Device.WiFi.AccessPoint.%d.Security.ModeEnabled", slot), modeStr, "xsd:string",
			})
			if password != "" {
				paramValues = append(paramValues, []interface{}{
					fmt.Sprintf("Device.WiFi.AccessPoint.%d.Security.KeyPassphrase", slot), password, "xsd:string",
				})
			}
		}
		if req.Channel != nil && *req.Channel >= 0 {
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("Device.WiFi.Radio.%d.Channel", slot), *req.Channel, "xsd:unsignedInt",
			})
		}
	} else {
		// Standard TR-098
		paramValues = append(paramValues, []interface{}{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.SSID", slot), ssid, "xsd:string",
		})
		if req.Enabled != nil {
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.Enable", slot), *req.Enabled, "xsd:boolean",
			})
		}

		// Security Mode (BeaconType)
		switch secMode {
		case "None":
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.BeaconType", slot), "None", "xsd:string",
			})
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.BasicEncryptionModes", slot), "None", "xsd:string",
			})
		case "WPAand11i":
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.BeaconType", slot), "WPAand11i", "xsd:string",
			})
			encMode := "TKIPandAESEncryption"
			if req.Encryption != "" {
				encMode = req.Encryption
			}
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.WPAEncryptionModes", slot), encMode, "xsd:string",
			})
		default:
			// Default 11i (WPA2-PSK)
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.BeaconType", slot), "11i", "xsd:string",
			})
			encMode := "AESEncryption"
			if req.Encryption != "" {
				encMode = req.Encryption
			}
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.WPAEncryptionModes", slot), encMode, "xsd:string",
			})
		}

		// Password passphrase
		if secMode != "None" && password != "" {
			if hasDirectKey {
				paramValues = append(paramValues, []interface{}{
					directKeyPath, password, "xsd:string",
				})
			} else if hasZteDirectKey {
				paramValues = append(paramValues, []interface{}{
					zteDirectKeyPath, password, "xsd:string",
				})
			} else {
				paramValues = append(paramValues, []interface{}{
					fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.PreSharedKey.1.KeyPassphrase", slot), password, "xsd:string",
				})
			}
		}

		// Channel (0 = Auto, 1-13)
		if req.Channel != nil && *req.Channel >= 0 {
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.Channel", slot), *req.Channel, "xsd:unsignedInt",
			})
		}

		// Transmit Power (20, 50, 75, 100)
		if req.TxPower != nil && *req.TxPower > 0 {
			paramValues = append(paramValues, []interface{}{
				fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.TransmitPower", slot), *req.TxPower, "xsd:unsignedInt",
			})
		}
	}

	// Send task to GenieACS (with connection_request = true to push immediately)
	sendErr := s.client.SendTask(ctx, targetDevID, genieacs.TaskRequest{
		Name:            "setParameterValues",
		ParameterValues: paramValues,
	}, true)

	// Persist to database for primary SSID (slot 1) so tenant always has record of current/configured WiFi
	if slot == 1 && s.repo != nil && tenantID != uuid.Nil {
		if err := s.repo.UpdateWiFi(ctx, tenantID, deviceID, ssid, password); err != nil {
			log.Warn().Err(err).Str("device", deviceID).Msg("ACS: UpdateWiFi failed")
		}
	}

	if sendErr != nil {
		return fmt.Errorf("perintah dikirim ke antrean, namun peringatan ACS: %w", sendErr)
	}

	if s.client != nil {
		s.client.InvalidateCache()
	}

	return nil
}

// SetWANPayload holds parameters for configuring WAN connection on ONT.
type SetWANPayload struct {
	Slot        int    `json:"slot"`                   // 1..4 (default 1)
	Mode        string `json:"mode"`                   // PPPoE, IPoE (DHCP), Bridge
	Username    string `json:"username,omitempty"`     // PPPoE username
	Password    string `json:"password,omitempty"`     // PPPoE password
	VLANID      int    `json:"vlan_id,omitempty"`      // 0 for untagged, or 1..4094
	ServiceList string `json:"service_list,omitempty"` // default "INTERNET"
	NATEnabled  *bool  `json:"nat_enabled,omitempty"`  // default true for PPPoE/IPoE
}

// SetWAN configures WAN connection (PPPoE, IPoE, or Bridge), VLAN, and Credentials on ONT.
func (s *ACSService) SetWAN(ctx context.Context, tenantID uuid.UUID, deviceID string, req SetWANPayload) error {
	slot := req.Slot
	if slot <= 0 {
		slot = 1
	}

	mode := strings.ToUpper(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "PPPOE"
	}
	if mode != "PPPOE" && mode != "IPOE" && mode != "DHCP" && mode != "BRIDGE" {
		return fmt.Errorf("mode WAN tidak valid (harus PPPoE, IPoE, atau Bridge)")
	}

	serviceList := strings.TrimSpace(req.ServiceList)
	if serviceList == "" {
		serviceList = "INTERNET"
	}

	natEnabled := true
	if mode == "BRIDGE" {
		natEnabled = false
	}
	if req.NATEnabled != nil {
		natEnabled = *req.NATEnabled
	}

	var targetDevID = deviceID
	if s.repo != nil && tenantID != uuid.Nil {
		reg, err := s.repo.GetByDeviceID(ctx, deviceID)
		if err != nil || reg.TenantID != tenantID {
			return fmt.Errorf("akses ditolak: perangkat ini tidak terdaftar di tenant Anda")
		}
		if reg.DeviceID != "" && strings.Contains(reg.DeviceID, "-") {
			targetDevID = reg.DeviceID
		}
	}

	raw, _ := s.client.GetRawDevice(ctx, targetDevID)

	var paramValues [][]interface{}

	switch mode {
	case "PPPOE":
		connPath := fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANPPPConnection.1", slot)
		paramValues = append(paramValues,
			[]interface{}{connPath + ".Enable", true, "xsd:boolean"},
			[]interface{}{connPath + ".ConnectionType", "IP_Routed", "xsd:string"},
			[]interface{}{connPath + ".NATEnable", natEnabled, "xsd:boolean"},
		)
		if req.Username != "" {
			paramValues = append(paramValues, []interface{}{connPath + ".Username", req.Username, "xsd:string"})
		}
		if req.Password != "" {
			paramValues = append(paramValues, []interface{}{connPath + ".Password", req.Password, "xsd:string"})
		}
		connName := fmt.Sprintf("%d_INTERNET_R", slot)
		if req.VLANID > 0 {
			connName = fmt.Sprintf("%d_INTERNET_R_VID_%d", slot, req.VLANID)
			paramValues = append(paramValues,
				[]interface{}{fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANEthernetInterfaceConfig.VLANIDMark", slot), req.VLANID, "xsd:unsignedInt"},
			)
			if raw != nil && pathExistsInTree(raw, connPath+".X_HW_VLAN") {
				paramValues = append(paramValues, []interface{}{connPath + ".X_HW_VLAN", req.VLANID, "xsd:unsignedInt"})
			}
			if raw != nil && pathExistsInTree(raw, connPath+".X_ZTE-COM_VLAN") {
				paramValues = append(paramValues, []interface{}{connPath + ".X_ZTE-COM_VLAN", req.VLANID, "xsd:unsignedInt"})
			}
		}
		paramValues = append(paramValues, []interface{}{connPath + ".Name", connName, "xsd:string"})

		if raw != nil && pathExistsInTree(raw, connPath+".X_HW_ServiceList") {
			paramValues = append(paramValues, []interface{}{connPath + ".X_HW_ServiceList", serviceList, "xsd:string"})
		}
		if raw != nil && pathExistsInTree(raw, connPath+".X_ZTE-COM_ServiceList") {
			paramValues = append(paramValues, []interface{}{connPath + ".X_ZTE-COM_ServiceList", serviceList, "xsd:string"})
		}
	case "BRIDGE":
		connPath := fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANPPPConnection.1", slot)
		paramValues = append(paramValues,
			[]interface{}{connPath + ".Enable", true, "xsd:boolean"},
			[]interface{}{connPath + ".ConnectionType", "PPPoE_Bridged", "xsd:string"},
			[]interface{}{connPath + ".NATEnable", false, "xsd:boolean"},
		)
		connName := fmt.Sprintf("%d_INTERNET_B", slot)
		if req.VLANID > 0 {
			connName = fmt.Sprintf("%d_INTERNET_B_VID_%d", slot, req.VLANID)
			paramValues = append(paramValues,
				[]interface{}{fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANEthernetInterfaceConfig.VLANIDMark", slot), req.VLANID, "xsd:unsignedInt"},
			)
			if raw != nil && pathExistsInTree(raw, connPath+".X_HW_VLAN") {
				paramValues = append(paramValues, []interface{}{connPath + ".X_HW_VLAN", req.VLANID, "xsd:unsignedInt"})
			}
		}
		paramValues = append(paramValues, []interface{}{connPath + ".Name", connName, "xsd:string"})
	default:
		// IPoE / DHCP
		connPath := fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANIPConnection.1", slot)
		paramValues = append(paramValues,
			[]interface{}{connPath + ".Enable", true, "xsd:boolean"},
			[]interface{}{connPath + ".ConnectionType", "IP_Routed", "xsd:string"},
			[]interface{}{connPath + ".AddressingType", "DHCP", "xsd:string"},
			[]interface{}{connPath + ".NATEnable", natEnabled, "xsd:boolean"},
		)
		connName := fmt.Sprintf("%d_INTERNET_IP_R", slot)
		if req.VLANID > 0 {
			connName = fmt.Sprintf("%d_INTERNET_IP_R_VID_%d", slot, req.VLANID)
			paramValues = append(paramValues,
				[]interface{}{fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANEthernetInterfaceConfig.VLANIDMark", slot), req.VLANID, "xsd:unsignedInt"},
			)
		}
		paramValues = append(paramValues, []interface{}{connPath + ".Name", connName, "xsd:string"})
	}

	sendErr := s.client.SendTask(ctx, targetDevID, genieacs.TaskRequest{
		Name:            "setParameterValues",
		ParameterValues: paramValues,
	}, true)

	if sendErr != nil {
		return fmt.Errorf("perintah WAN dikirim ke antrean, namun peringatan ACS: %w", sendErr)
	}

	if s.client != nil {
		s.client.InvalidateCache()
	}

	return nil
}

// SetInformInterval configures the TR-069 PeriodicInformInterval on the ONT.
// intervalSeconds is the interval in seconds (e.g. 60, 120, 300, 600).
// Pushes the value immediately via connection_request.
func (s *ACSService) SetInformInterval(ctx context.Context, tenantID uuid.UUID, deviceID string, intervalSeconds int) error {
	if intervalSeconds < 30 {
		return fmt.Errorf("interval minimal 30 detik")
	}
	if intervalSeconds > 86400 {
		return fmt.Errorf("interval maksimal 86400 detik (24 jam)")
	}

	var targetDevID = deviceID
	if s.repo != nil && tenantID != uuid.Nil {
		reg, err := s.repo.GetByDeviceID(ctx, deviceID)
		if err != nil || reg.TenantID != tenantID {
			return fmt.Errorf("akses ditolak: perangkat ini tidak terdaftar di tenant Anda")
		}
		if reg.DeviceID != "" && strings.Contains(reg.DeviceID, "-") {
			targetDevID = reg.DeviceID
		}
	}

	// Detect TR-181 vs TR-098 parameter tree model
	var isTR181 bool
	if s.client != nil {
		if rawDev, err := s.client.GetRawDevice(ctx, targetDevID); err == nil && rawDev != nil {
			if pathExistsInTree(rawDev, "Device.ManagementServer") {
				isTR181 = true
			}
		}
	}

	var paramValues [][]interface{}
	if isTR181 {
		paramValues = [][]interface{}{
			{"Device.ManagementServer.PeriodicInformInterval", intervalSeconds, "xsd:unsignedInt"},
			{"Device.ManagementServer.PeriodicInformEnable", true, "xsd:boolean"},
		}
	} else {
		// Standard TR-098 path (Huawei, ZTE, Fiberhome, VSOL)
		paramValues = [][]interface{}{
			{"InternetGatewayDevice.ManagementServer.PeriodicInformInterval", intervalSeconds, "xsd:unsignedInt"},
			{"InternetGatewayDevice.ManagementServer.PeriodicInformEnable", true, "xsd:boolean"},
		}
	}

	sendErr := s.client.SendTask(ctx, targetDevID, genieacs.TaskRequest{
		Name:            "setParameterValues",
		ParameterValues: paramValues,
	}, true)

	// Persist inform interval to database so future threshold calculations use this value
	if s.repo != nil && tenantID != uuid.Nil {
		if err := s.repo.UpdateInformInterval(ctx, tenantID, deviceID, intervalSeconds); err != nil {
			log.Warn().Err(err).Str("device", deviceID).Msg("ACS: UpdateInformInterval failed")
		}
	}

	if sendErr == nil && s.client != nil {
		s.client.InvalidateCache()
	}

	return sendErr
}

// Refresh triggers targeted parameter refresh for telemetry, WAN, WiFi, and hosts.
func (s *ACSService) Refresh(ctx context.Context, tenantID uuid.UUID, deviceID string) error {
	var targetDevID = deviceID
	if s.repo != nil && tenantID != uuid.Nil {
		reg, err := s.repo.GetByDeviceID(ctx, deviceID)
		if err != nil || reg.TenantID != tenantID {
			return fmt.Errorf("akses ditolak: perangkat ini tidak terdaftar di tenant Anda")
		}
		if reg.DeviceID != "" && strings.Contains(reg.DeviceID, "-") {
			targetDevID = reg.DeviceID
		}
	}

	isTR181 := false
	if rawDev, err := s.client.GetRawDevice(ctx, targetDevID); err == nil && rawDev != nil {
		if pathExistsInTree(rawDev, "Device.ManagementServer") && !pathExistsInTree(rawDev, "InternetGatewayDevice.WANDevice") {
			isTR181 = true
		}
	}

	var subtrees []string
	if isTR181 {
		subtrees = []string{
			"Device.DeviceInfo",
			"Device.Optical",
			"Device.WiFi",
			"Device.Hosts",
			"Device.ManagementServer",
		}
	} else {
		// Targeted TR-098 subtrees avoid Huawei/ZTE full-root refreshObject timeouts.
		subtrees = []string{
			"InternetGatewayDevice.DeviceInfo",
			"InternetGatewayDevice.WANDevice.1",
			"InternetGatewayDevice.LANDevice.1.WLANConfiguration",
			"InternetGatewayDevice.LANDevice.1.Hosts",
			"InternetGatewayDevice.ManagementServer",
		}
	}

	err := s.client.RefreshObjects(ctx, targetDevID, subtrees)
	if err == nil && s.client != nil {
		s.client.InvalidateCache()
	}
	return err
}

// calculateDeviceOnlineStatus determines if an ONT is currently online based on LastInform
// and the dynamic InformInterval (taking both device-reported and DB-configured values into account).
// It returns (isOnline, effectiveIntervalSec).
func (s *ACSService) calculateDeviceOnlineStatus(dev genieacs.DeviceSummary, regInformInterval int) (bool, int) {
	if dev.LastInform.IsZero() {
		return false, 300
	}

	effectiveInterval := 300
	if dev.InformInterval > 0 {
		effectiveInterval = dev.InformInterval
	} else if regInformInterval > 0 {
		effectiveInterval = regInformInterval
	}

	// Safety protection for idle ONTs:
	// If the device is running with a higher interval (e.g. 300s) than requested by DB (e.g. 60s),
	// or vice versa, honor the larger interval so an idle modem is not falsely marked offline!
	if dev.InformInterval > 0 && dev.InformInterval > effectiveInterval {
		effectiveInterval = dev.InformInterval
	}
	if regInformInterval > 0 && regInformInterval > effectiveInterval {
		effectiveInterval = regInformInterval
	}

	// Dynamic threshold calculation:
	// TR-069 periodic inform can have minor network latency, CWMP session queueing, or retry backoffs.
	// We give at least 1.5x interval or interval + 60s (whichever is larger), with a floor of 2 minutes.
	threshold := time.Duration(effectiveInterval)*time.Second + 60*time.Second
	if multThreshold := time.Duration(float64(effectiveInterval)*1.5) * time.Second; multThreshold > threshold {
		threshold = multThreshold
	}
	if threshold < 2*time.Minute {
		threshold = 2 * time.Minute
	}

	isOnline := time.Since(dev.LastInform) <= threshold
	return isOnline, effectiveInterval
}

// normalizeDevice parses raw GenieACS device JSON into standardized DeviceSummary.
func (s *ACSService) normalizeDevice(raw map[string]interface{}) genieacs.DeviceSummary {
	dev := genieacs.DeviceSummary{
		ID:     getString(raw, "_id"),
		Status: "offline",
	}

	// Last inform time
	if lastInformStr := getString(raw, "_lastInform"); lastInformStr != "" {
		if t, err := time.Parse(time.RFC3339Nano, lastInformStr); err == nil {
			dev.LastInform = t
			// Default heuristic for unassigned devices: 5.5 minutes (standard 300s inform + 30s jitter)
			if time.Since(t) <= 5*time.Minute+30*time.Second {
				dev.Status = "online"
			}
		}
	}

	// Device identity
	dev.SerialNumber = findStringInTree(raw, []string{
		"DeviceID.SerialNumber",
		"_deviceId._SerialNumber",
		"InternetGatewayDevice.DeviceInfo.SerialNumber",
		"Device.DeviceInfo.SerialNumber",
	})
	if dev.SerialNumber == "" {
		dev.SerialNumber = dev.ID
	}

	dev.ProductClass = findStringInTree(raw, []string{
		"DeviceID.ProductClass",
		"_deviceId._ProductClass",
		"InternetGatewayDevice.DeviceInfo.ProductClass",
		"Device.DeviceInfo.ProductClass",
	})

	dev.Manufacturer = findStringInTree(raw, []string{
		"DeviceID.Manufacturer",
		"_deviceId._Manufacturer",
		"InternetGatewayDevice.DeviceInfo.Manufacturer",
		"Device.DeviceInfo.Manufacturer",
	})

	dev.OUI = findStringInTree(raw, []string{
		"DeviceID.OUI",
		"_deviceId._OUI",
		"InternetGatewayDevice.DeviceInfo.ManufacturerOUI",
		"Device.DeviceInfo.ManufacturerOUI",
	})

	dev.SoftwareVersion = findStringInTree(raw, []string{
		"InternetGatewayDevice.DeviceInfo.SoftwareVersion",
		"Device.DeviceInfo.SoftwareVersion",
	})

	dev.HardwareVersion = findStringInTree(raw, []string{
		"InternetGatewayDevice.DeviceInfo.HardwareVersion",
		"Device.DeviceInfo.HardwareVersion",
	})

	// WAN Interfaces extraction across WANConnectionDevice 1..4 and connection instances 1..4 (PPP & IP)
	dev.WANList = extractWANConfigs(raw)

	if len(dev.WANList) > 0 {
		dev.WAN = selectPrimaryWAN(dev.WANList)
	}

	// External IP priority: Primary WAN valid IP -> any WAN valid IP -> candidate tree -> _ip fallback
	if dev.WAN != nil && isValidWANIP(dev.WAN.ExternalIP) {
		dev.IPAddress = dev.WAN.ExternalIP
	} else {
		for _, w := range dev.WANList {
			if isValidWANIP(w.ExternalIP) {
				dev.IPAddress = w.ExternalIP
				break
			}
		}
	}
	if dev.IPAddress == "" {
		var ipCandidates []string
		for slot := 1; slot <= 4; slot++ {
			ipCandidates = append(ipCandidates,
				fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANPPPConnection.1.ExternalIPAddress", slot),
				fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANIPConnection.1.ExternalIPAddress", slot),
			)
		}
		ipCandidates = append(ipCandidates,
			"Device.IP.Interface.1.IPv4Address.1.IPAddress",
			"InternetGatewayDevice.ManagementServer.ConnectionRequestURL",
		)
		ipVal := findIPInTree(raw, ipCandidates)
		if ipVal != "" {
			dev.IPAddress = ipVal
		} else {
			dev.IPAddress = getString(raw, "_ip")
		}
	}

	// MAC Address priority: Primary WAN valid MAC -> any WAN valid MAC -> candidate tree (skip 00:00:00:00:00:00)
	if dev.WAN != nil && isValidMAC(dev.WAN.MACAddress) {
		dev.MACAddress = dev.WAN.MACAddress
	} else {
		for _, w := range dev.WANList {
			if isValidMAC(w.MACAddress) {
				dev.MACAddress = w.MACAddress
				break
			}
		}
	}
	if dev.MACAddress == "" {
		var macCandidates []string
		for slot := 1; slot <= 4; slot++ {
			macCandidates = append(macCandidates,
				fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANPPPConnection.1.MACAddress", slot),
				fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANPPPConnection.2.MACAddress", slot),
				fmt.Sprintf("InternetGatewayDevice.WANDevice.1.WANConnectionDevice.%d.WANIPConnection.1.MACAddress", slot),
			)
		}
		macCandidates = append(macCandidates,
			"InternetGatewayDevice.LANDevice.1.LANEthernetInterfaceConfig.1.MACAddress",
			"InternetGatewayDevice.LANDevice.1.LANHostConfigManagement.MACAddress",
			"InternetGatewayDevice.DeviceInfo.MACAddress",
			"InternetGatewayDevice.DeviceInfo.X_ZTE_COM_BaseMAC",
			"InternetGatewayDevice.DeviceInfo.X_HW_BaseMac",
			"Device.Ethernet.Interface.1.MACAddress",
			"InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.BSSID",
		)
		for _, p := range macCandidates {
			if val := findStringInTree(raw, []string{p}); isValidMAC(val) {
				dev.MACAddress = val
				break
			}
		}
	}

	// Optical Power (RX / TX in dBm), Temperature (°C), Voltage (V)
	// Tier 1: GenieACS VirtualParameters (pre-normalized by ACS JS on Inform)
	// Tier 2: Known vendor-specific paths
	// Tier 3: Dynamic Tree Scanner fallback across WANDevice/Optical/DeviceInfo for unknown models
	dev.RxPowerDBm = extractOpticalRX(raw)
	dev.TxPowerDBm = extractOpticalTX(raw)
	dev.TemperatureCelsius = extractOpticalTemp(raw)
	dev.VoltageVolts = extractOpticalVoltage(raw)

	// Multi-SSID Info: scan all existing numeric WLAN indices dynamically (1..N)
	wlanSlots := collectNumericIndices(raw, []string{
		"InternetGatewayDevice.LANDevice.1.WLANConfiguration",
		"Device.WiFi.SSID",
	})
	for _, slot := range wlanSlots {
		ssidName := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.SSID", slot),
			fmt.Sprintf("Device.WiFi.SSID.%d.SSID", slot),
		})
		if ssidName == "" {
			continue
		}
		enableStr := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.Enable", slot),
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.RadioEnabled", slot),
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.X_HW_RadioEnable", slot),
			fmt.Sprintf("Device.WiFi.Radio.%d.Enable", slot),
		})
		statusStr := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.Status", slot),
			fmt.Sprintf("Device.WiFi.SSID.%d.Status", slot),
		})
		bssid := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.BSSID", slot),
			fmt.Sprintf("Device.WiFi.SSID.%d.BSSID", slot),
		})

		// Determine enabled state:
		// 1. If Enable/_value was fetched: use it ("1", "true" = on)
		// 2. If Status was fetched: "Up" = enabled
		// 3. If neither was fetched (both empty) but SSID name exists: assume enabled
		var isEnabled bool
		if enableStr != "" {
			isEnabled = (enableStr == "1" || strings.EqualFold(enableStr, "true"))
		} else if statusStr != "" {
			isEnabled = strings.EqualFold(statusStr, "Up")
		} else {
			// No enable/status data fetched yet, but SSID exists → assume enabled
			isEnabled = true
		}

		secMode := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.BeaconType", slot),
			fmt.Sprintf("Device.WiFi.AccessPoint.%d.Security.ModeEnabled", slot),
		})
		encMode := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.WPAEncryptionModes", slot),
		})
		chStr := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.Channel", slot),
			fmt.Sprintf("Device.WiFi.Radio.%d.Channel", slot),
		})
		chVal, _ := strconv.Atoi(chStr)

		dev.SSIDList = append(dev.SSIDList, genieacs.WiFiSSID{
			Index:        slot,
			SSID:         ssidName,
			Enabled:      isEnabled,
			BSSID:        bssid,
			SecurityMode: secMode,
			Encryption:   encMode,
			Channel:      chVal,
		})
	}

	primaryWLANSlot := 1
	if len(dev.SSIDList) > 0 {
		// Default primary SSID is first slot or first enabled
		dev.SSID = dev.SSIDList[0].SSID
		primaryWLANSlot = dev.SSIDList[0].Index
		for _, item := range dev.SSIDList {
			if item.Enabled {
				dev.SSID = item.SSID
				dev.WiFiEnabled = true
				primaryWLANSlot = item.Index
				break
			}
		}
	} else {
		dev.SSID = findStringInTree(raw, []string{
			"InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.SSID",
			"Device.WiFi.SSID.1.SSID",
		})
		wifiEnabledStr := findStringInTree(raw, []string{
			"InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.Enable",
			"Device.WiFi.Radio.1.Enable",
		})
		dev.WiFiEnabled = (wifiEnabledStr == "1" || strings.ToLower(wifiEnabledStr) == "true")
	}

	// WiFi Password extraction across multiple vendors (TR-098 & TR-181)
	dev.WiFiPassword = findStringInTree(raw, []string{
		fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.PreSharedKey.1.KeyPassphrase", primaryWLANSlot),
		fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.KeyPassphrase", primaryWLANSlot),
		fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.X_ZTE-COM_KeyPassphrase", primaryWLANSlot),
		fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.PreSharedKey.1.PreSharedKey", primaryWLANSlot),
		fmt.Sprintf("Device.WiFi.AccessPoint.%d.Security.KeyPassphrase", primaryWLANSlot),
	})

	dev.SecurityMode = findStringInTree(raw, []string{
		fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.BeaconType", primaryWLANSlot),
		fmt.Sprintf("Device.WiFi.AccessPoint.%d.Security.ModeEnabled", primaryWLANSlot),
	})
	if chStr := findStringInTree(raw, []string{
		fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.Channel", primaryWLANSlot),
		fmt.Sprintf("Device.WiFi.Radio.%d.Channel", primaryWLANSlot),
	}); chStr != "" {
		dev.WiFiChannel, _ = strconv.Atoi(chStr)
	}
	if pwrStr := findStringInTree(raw, []string{
		fmt.Sprintf("InternetGatewayDevice.LANDevice.1.WLANConfiguration.%d.TransmitPower", primaryWLANSlot),
		fmt.Sprintf("Device.WiFi.Radio.%d.TransmitPower", primaryWLANSlot),
	}); pwrStr != "" {
		dev.WiFiTxPower, _ = strconv.Atoi(pwrStr)
	}

	// Connected Hosts (LAN/WLAN client devices) scanned dynamically across all existing indices
	hostIndices := collectNumericIndices(raw, []string{
		"InternetGatewayDevice.LANDevice.1.Hosts.Host",
		"Device.Hosts.Host",
	})
	for _, hostIdx := range hostIndices {
		mac := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.Hosts.Host.%d.MACAddress", hostIdx),
			fmt.Sprintf("Device.Hosts.Host.%d.PhysAddress", hostIdx),
		})
		ip := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.Hosts.Host.%d.IPAddress", hostIdx),
			fmt.Sprintf("Device.Hosts.Host.%d.IPAddress", hostIdx),
		})
		if mac == "" && ip == "" {
			continue
		}
		hostname := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.Hosts.Host.%d.HostName", hostIdx),
			fmt.Sprintf("Device.Hosts.Host.%d.HostName", hostIdx),
		})
		activeStr := findStringInTree(raw, []string{
			fmt.Sprintf("InternetGatewayDevice.LANDevice.1.Hosts.Host.%d.Active", hostIdx),
			fmt.Sprintf("Device.Hosts.Host.%d.Active", hostIdx),
		})
		isActive := (activeStr == "1" || strings.ToLower(activeStr) == "true" || activeStr == "")
		dev.ConnectedHosts = append(dev.ConnectedHosts, genieacs.ConnectedHost{
			HostName:   hostname,
			IPAddress:  ip,
			MACAddress: mac,
			Active:     isActive,
		})
	}

	// Uptime (seconds since boot)
	rawUptime, _ := findUptimeInTree(raw, []string{
		"InternetGatewayDevice.DeviceInfo.UpTime",
		"Device.DeviceInfo.UpTime",
		// ZTE F460/ELWR sometimes uses X_ZTE_COM prefix
		"InternetGatewayDevice.DeviceInfo.X_ZTE_COM_DeviceInfo.UpTime",
		"InternetGatewayDevice.X_ZTE_COM_DeviceInfo.UpTime",
	})
	if rawUptime > 0 {
		dev.UptimeSeconds = rawUptime
	}
	// Periodic Inform Interval extraction from device parameter tree (TR-098 & TR-181)
	intervalStr := findStringInTree(raw, []string{
		"InternetGatewayDevice.ManagementServer.PeriodicInformInterval",
		"Device.ManagementServer.PeriodicInformInterval",
	})
	if intervalStr != "" {
		if v, err := strconv.Atoi(intervalStr); err == nil && v > 0 {
			dev.InformInterval = v
		}
	}

	dev.TelemetryStatus, dev.TelemetryNote = computeTelemetryStatus(raw, dev)
	return dev
}

// isNonONTDevice returns true for GenieACS internal discovery entries
// that are not real ONT/CPE devices (e.g. CWMP discovery service proxies).
func isNonONTDevice(dev genieacs.DeviceSummary) bool {
	id := strings.ToUpper(dev.ID)
	// GenieACS discovery service creates entries with IDs like
	// "000000-DISCOVERYSERVICE" or "00259E-DISCOVERYSERVICE-..."
	if strings.Contains(id, "DISCOVERYSERVICE") {
		return true
	}
	// Also skip devices where both ProductClass and Manufacturer are empty
	// AND the ID looks like a service identifier (all uppercase letters/digits, no dash pattern)
	if dev.ProductClass == "" && dev.Manufacturer == "" && dev.SerialNumber == dev.ID {
		return true
	}
	return false
}

func pathExistsInTree(m map[string]interface{}, path string) bool {
	parts := strings.Split(path, ".")
	var current interface{} = m
	for _, part := range parts {
		currMap, ok := current.(map[string]interface{})
		if !ok {
			return false
		}
		current, ok = currMap[part]
		if !ok {
			return false
		}
	}
	return current != nil
}

// Helpers
func getString(m map[string]interface{}, key string) string {
	if val, ok := m[key]; ok {
		if str, ok := val.(string); ok {
			return str
		}
	}
	return ""
}

// findStringInTree searches for the first non-empty value across multiple paths.
// If a path exists but has no valid _value, it continues to the next path instead of aborting.
func findStringInTree(m map[string]interface{}, paths []string) string {
	_, val := findFirstInTree(m, paths)
	return val
}

// findFirstInTree searches across paths and returns the matching path alongside its string value.
func findFirstInTree(m map[string]interface{}, paths []string) (string, string) {
	for _, p := range paths {
		parts := strings.Split(p, ".")
		var current interface{} = m
		found := true

		for _, part := range parts {
			currMap, ok := current.(map[string]interface{})
			if !ok {
				found = false
				break
			}
			current, ok = currMap[part]
			if !ok {
				found = false
				break
			}
		}

		if found && current != nil {
			// GenieACS leaf values are typically objects: {"_value": "...", "_type": "xsd:string"}
			if leafMap, ok := current.(map[string]interface{}); ok {
				if v, ok := leafMap["_value"]; ok && v != nil {
					strVal := strings.TrimSpace(fmt.Sprintf("%v", v))
					if strVal != "" && strVal != "<nil>" {
						return p, strVal
					}
				}
				// If leaf has metadata keys (_object, _writable) but no valid _value,
				// do NOT abort! Continue searching the next candidate path.
				continue
			}
			strVal := strings.TrimSpace(fmt.Sprintf("%v", current))
			if strVal != "" && strVal != "<nil>" {
				return p, strVal
			}
		}
	}
	return "", ""
}

func isValidWANIP(ip string) bool {
	ip = strings.TrimSpace(ip)
	return ip != "" && ip != "0.0.0.0" && ip != "::"
}

func isValidMAC(mac string) bool {
	mac = strings.TrimSpace(mac)
	return mac != "" && mac != "00:00:00:00:00:00" && mac != "00-00-00-00-00-00"
}

// extractWANConfigs dynamically scans WANDevice, WANConnectionDevice, WANPPPConnection, and WANIPConnection instances.
func extractWANConfigs(raw map[string]interface{}) []genieacs.WANConfig {
	var list []genieacs.WANConfig
	wanDevIndices := collectNumericIndices(raw, []string{"InternetGatewayDevice.WANDevice"})
	if len(wanDevIndices) == 0 {
		wanDevIndices = []int{1}
	}

	for _, wanDevIdx := range wanDevIndices {
		connBase := fmt.Sprintf("InternetGatewayDevice.WANDevice.%d.WANConnectionDevice", wanDevIdx)
		slots := collectNumericIndices(raw, []string{connBase})
		for _, slot := range slots {
			slotPrefix := fmt.Sprintf("%s.%d", connBase, slot)
			slotVLAN := findStringInTree(raw, []string{
				slotPrefix + ".WANEthernetInterfaceConfig.VLANIDMark",
			})

			// 1. WAN PPP Connections (PPPoE / Bridged PPP) across all dynamic instances
			pppInsts := collectNumericIndices(raw, []string{slotPrefix + ".WANPPPConnection"})
			for _, inst := range pppInsts {
				prefix := fmt.Sprintf("%s.WANPPPConnection.%d", slotPrefix, inst)
				username := findStringInTree(raw, []string{prefix + ".Username"})
				connType := findStringInTree(raw, []string{prefix + ".ConnectionType"})
				status := findStringInTree(raw, []string{prefix + ".ConnectionStatus"})
				extIP := findStringInTree(raw, []string{prefix + ".ExternalIPAddress"})
				name := findStringInTree(raw, []string{prefix + ".Name"})

				if username == "" && extIP == "" && connType == "" && name == "" {
					continue
				}

				wanMode := "PPPoE"
				if strings.Contains(strings.ToUpper(connType), "BRIDGE") {
					wanMode = "Bridge"
				}
				list = append(list, buildWANConfigEntry(raw, prefix, len(list)+1, name, wanMode, username, status, extIP, "PPPoE", slotVLAN))
			}

			// 2. WAN IP Connections (DHCP / Static / IP_Bridged) across all dynamic instances
			ipInsts := collectNumericIndices(raw, []string{slotPrefix + ".WANIPConnection"})
			for _, inst := range ipInsts {
				prefix := fmt.Sprintf("%s.WANIPConnection.%d", slotPrefix, inst)
				connType := findStringInTree(raw, []string{prefix + ".ConnectionType"})
				addrType := findStringInTree(raw, []string{prefix + ".AddressingType"})
				status := findStringInTree(raw, []string{prefix + ".ConnectionStatus"})
				extIP := findStringInTree(raw, []string{prefix + ".ExternalIPAddress"})
				name := findStringInTree(raw, []string{prefix + ".Name"})

				if extIP == "" && connType == "" && addrType == "" && name == "" {
					continue
				}

				wanMode := "IPoE"
				if strings.Contains(strings.ToUpper(connType), "BRIDGE") {
					wanMode = "Bridge"
				}
				list = append(list, buildWANConfigEntry(raw, prefix, len(list)+1, name, wanMode, "", status, extIP, addrType, slotVLAN))
			}
		}
	}
	return list
}

func buildWANConfigEntry(
	raw map[string]interface{},
	prefix string,
	index int,
	name, mode, username, status, extIP, addrType, slotVLAN string,
) genieacs.WANConfig {
	natStr := findStringInTree(raw, []string{prefix + ".NATEnable", prefix + ".NATEnabled"})
	serviceList := findStringInTree(raw, []string{
		prefix + ".X_HW_ServiceList",
		prefix + ".X_ZTE-COM_ServiceList",
		prefix + ".X_CMCC_ServiceList",
		prefix + ".X_CT-COM_ServiceList",
	})
	vlanStr := findStringInTree(raw, []string{
		prefix + ".X_HW_VLAN",
		prefix + ".X_ZTE-COM_VLAN",
		prefix + ".X_CMCC_VLANIDMark",
		prefix + ".X_CT-COM_VLANIDMark",
	})
	if vlanStr == "" {
		vlanStr = slotVLAN
	}
	vlanID, _ := strconv.Atoi(vlanStr)

	return genieacs.WANConfig{
		Index:            index,
		Name:             name,
		Mode:             mode,
		Username:         username,
		VLANID:           vlanID,
		ConnectionStatus: status,
		ExternalIP:       extIP,
		DefaultGateway:   findStringInTree(raw, []string{prefix + ".DefaultGateway"}),
		DNSServers:       findStringInTree(raw, []string{prefix + ".DNSServers"}),
		MACAddress:       findStringInTree(raw, []string{prefix + ".MACAddress"}),
		NATEnabled:       (natStr == "1" || strings.EqualFold(natStr, "true")),
		ServiceList:      serviceList,
		AddressingType:   addrType,
	}
}

// selectPrimaryWAN picks the most representative WAN connection (preferring connected routed WANs with a valid IP).
func selectPrimaryWAN(wanList []genieacs.WANConfig) *genieacs.WANConfig {
	bestIdx := 0
	bestScore := -1
	for i, w := range wanList {
		score := 0
		if strings.EqualFold(w.ConnectionStatus, "Connected") {
			score += 4
		}
		if !strings.EqualFold(w.Mode, "Bridge") {
			score += 2
		}
		if isValidWANIP(w.ExternalIP) {
			score += 8
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	return &wanList[bestIdx]
}

// parseOpticalPower converts raw vendor optical power values into dBm.
// China Telecom (X_CT-COM_*) and CMCC interface configs report linear 0.1 uW units; others report dBm / 0.01 dBm / 0.001 dBm.
func parseOpticalPower(path, rawVal string) *float64 {
	if rawVal == "" {
		return nil
	}
	f, err := strconv.ParseFloat(rawVal, 64)
	if err != nil {
		return nil
	}
	if strings.Contains(path, "X_CT-COM_") || strings.Contains(path, "X_CMCC_EponInterfaceConfig") || strings.Contains(path, "X_CMCC_GponInterfaceConfig") {
		if f > 0 {
			dbm := 10.0 * math.Log10(f*0.0001)
			return &dbm
		}
		if f == 0 {
			return nil
		}
	}
	switch {
	case math.Abs(f) > 10000:
		f = f / 1000.0
	case math.Abs(f) > 100:
		f = f / 100.0
	}
	return &f
}

// parseOpticalTemperature converts raw vendor transceiver temperature into Celsius.
// China Telecom (X_CT-COM_*) and CMCC interface configs use SFF-8472 1/256 °C units.
func parseOpticalTemperature(path, rawVal string) *float64 {
	if rawVal == "" {
		return nil
	}
	f, err := strconv.ParseFloat(rawVal, 64)
	if err != nil {
		return nil
	}
	if strings.Contains(path, "X_CT-COM_") || strings.Contains(path, "X_CMCC_EponInterfaceConfig") || strings.Contains(path, "X_CMCC_GponInterfaceConfig") {
		switch {
		case f > 22000:
			f = f / 1000.0
		case f >= 5120:
			f = f / 256.0
		case math.Abs(f) > 150:
			f = f / 100.0
		}
	} else {
		switch {
		case math.Abs(f) > 1000:
			f = f / 1000.0
		case math.Abs(f) > 150:
			f = f / 100.0
		}
	}
	if f >= -20 && f <= 125 {
		return &f
	}
	return nil
}

// findIPInTree searches across candidates for a valid IP address.
// It skips empty strings and "0.0.0.0", and extracts the host if a URL is provided.
func findIPInTree(m map[string]interface{}, paths []string) string {
	for _, p := range paths {
		val := findStringInTree(m, []string{p})
		if val == "" || val == "0.0.0.0" {
			continue
		}
		if strings.HasPrefix(val, "http://") || strings.HasPrefix(val, "https://") {
			if u, err := url.Parse(val); err == nil {
				host := u.Hostname()
				if host != "" && host != "0.0.0.0" {
					return host
				}
			}
			continue
		}
		return val
	}
	return ""
}

// findUptimeInTree searches for UpTime across paths, returning the raw seconds and its snapshot timestamp.
func findUptimeInTree(m map[string]interface{}, paths []string) (int64, time.Time) {
	for _, p := range paths {
		parts := strings.Split(p, ".")
		var current interface{} = m
		found := true

		for _, part := range parts {
			currMap, ok := current.(map[string]interface{})
			if !ok {
				found = false
				break
			}
			current, ok = currMap[part]
			if !ok {
				found = false
				break
			}
		}

		if found && current != nil {
			if leafMap, ok := current.(map[string]interface{}); ok {
				if v, ok := leafMap["_value"]; ok && v != nil {
					var rawSec int64
					var parsed bool
					strVal := strings.TrimSpace(fmt.Sprintf("%v", v))
					if u, err := strconv.ParseInt(strVal, 10, 64); err == nil {
						rawSec = u
						parsed = true
					} else if f, err := strconv.ParseFloat(strVal, 64); err == nil {
						rawSec = int64(f)
						parsed = true
					}
					if parsed && rawSec > 0 {
						var t time.Time
						if tsStr, ok := leafMap["_timestamp"].(string); ok && tsStr != "" {
							if parsedTime, err := time.Parse(time.RFC3339Nano, tsStr); err == nil {
								t = parsedTime
							}
						}
						return rawSec, t
					}
				}
				continue
			}
		}
	}
	return 0, time.Time{}
}

// extractPPPoEUsername searches for WAN PPPoE username configured on the ONT device dynamically.
func extractPPPoEUsername(raw map[string]interface{}) string {
	var candidates []string
	wanDevs := collectNumericIndices(raw, []string{"InternetGatewayDevice.WANDevice"})
	if len(wanDevs) == 0 {
		wanDevs = []int{1}
	}
	for _, wd := range wanDevs {
		connBase := fmt.Sprintf("InternetGatewayDevice.WANDevice.%d.WANConnectionDevice", wd)
		for _, slot := range collectNumericIndices(raw, []string{connBase}) {
			pppBase := fmt.Sprintf("%s.%d.WANPPPConnection", connBase, slot)
			for _, inst := range collectNumericIndices(raw, []string{pppBase}) {
				candidates = append(candidates, fmt.Sprintf("%s.%d.Username", pppBase, inst))
			}
		}
	}
	for _, idx := range collectNumericIndices(raw, []string{"Device.PPP.Interface"}) {
		candidates = append(candidates, fmt.Sprintf("Device.PPP.Interface.%d.Username", idx))
	}
	candidates = append(candidates, "Device.IP.Interface.1.Username")
	return findStringInTree(raw, candidates)
}

func extractOpticalRX(raw map[string]interface{}) *float64 {
	if _, vp := findFirstInTree(raw, []string{"VirtualParameters.RXPower"}); vp != "" {
		if v := parseOpticalPower("VirtualParameters.RXPower", vp); v != nil && *v >= -50 && *v <= 5 {
			return v
		}
	}
	rxPath, rxStr := findFirstInTree(raw, []string{
		"InternetGatewayDevice.WANDevice.1.X_ZTE-FTTH_WANPONInterfaceConfig.RXPower",
		"InternetGatewayDevice.WANDevice.1.X_ZTE_COM_WANPONInterfaceConfig.RXPower",
		"InternetGatewayDevice.WANDevice.1.X_ZTE_COM_WANPONInterfaceConfig.ReceivedOpticalPower",
		"InternetGatewayDevice.WANDevice.1.X_GponInterafceConfig.RXPower",
		"InternetGatewayDevice.WANDevice.1.X_GponInterfaceConfig.RXPower",
		"InternetGatewayDevice.WANDevice.1.X_HW_DEBUG.SMP.OPTIC.RxPower",
		"InternetGatewayDevice.WANDevice.1.X_HuaweiManagerServer.LoopInfo.ReceiveOpticalPower",
		"InternetGatewayDevice.WANDevice.1.X_HW_PON_INTERFACECONFIG.RXPower",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_EponInterfaceConfig.RXPower",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_GponInterfaceConfig.RXPower",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_EponInterfaceConfig.RXPower",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_GponInterfaceConfig.RXPower",
		"InternetGatewayDevice.WANDevice.1.X_FH_PON.RXPower",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_ONU.PON.RXPower",
		"Device.Optical.Interface.1.RxPower",
	})
	if v := parseOpticalPower(rxPath, rxStr); v != nil {
		return v
	}
	return scanOpticalMetricInTree(raw, []string{"InternetGatewayDevice.WANDevice", "Device.Optical"}, func(path, key, val string) *float64 {
		if !matchesOpticalKey(key, []string{"rxpower", "receiveopticalpower", "receivedopticalpower", "opticalrxpower", "ponrxpower", "opticrxpower", "rxopticalpower"}) {
			return nil
		}
		if v := parseOpticalPowerDynamic(path, val, false); v != nil && *v >= -50 && *v <= 5 {
			return v
		}
		return nil
	})
}

func extractOpticalTX(raw map[string]interface{}) *float64 {
	if _, vp := findFirstInTree(raw, []string{"VirtualParameters.TXPower"}); vp != "" {
		if v := parseOpticalPower("VirtualParameters.TXPower", vp); v != nil && *v >= -15 && *v <= 15 {
			return v
		}
	}
	txPath, txStr := findFirstInTree(raw, []string{
		"InternetGatewayDevice.WANDevice.1.X_ZTE-FTTH_WANPONInterfaceConfig.TXPower",
		"InternetGatewayDevice.WANDevice.1.X_ZTE_COM_WANPONInterfaceConfig.TXPower",
		"InternetGatewayDevice.WANDevice.1.X_ZTE_COM_WANPONInterfaceConfig.TransmitOpticalPower",
		"InternetGatewayDevice.WANDevice.1.X_GponInterafceConfig.TXPower",
		"InternetGatewayDevice.WANDevice.1.X_GponInterfaceConfig.TXPower",
		"InternetGatewayDevice.WANDevice.1.X_HW_DEBUG.SMP.OPTIC.TxPower",
		"InternetGatewayDevice.WANDevice.1.X_HW_PON_INTERFACECONFIG.TXPower",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_EponInterfaceConfig.TXPower",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_GponInterfaceConfig.TXPower",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_EponInterfaceConfig.TXPower",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_GponInterfaceConfig.TXPower",
		"InternetGatewayDevice.WANDevice.1.X_FH_PON.TXPower",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_ONU.PON.TXPower",
		"Device.Optical.Interface.1.TxPower",
	})
	if v := parseOpticalPower(txPath, txStr); v != nil {
		return v
	}
	return scanOpticalMetricInTree(raw, []string{"InternetGatewayDevice.WANDevice", "Device.Optical"}, func(path, key, val string) *float64 {
		if !matchesOpticalKey(key, []string{"txpower", "transmitopticalpower", "transmittedopticalpower", "opticaltxpower", "pontxpower", "optictxpower", "txopticalpower"}) {
			return nil
		}
		if v := parseOpticalPowerDynamic(path, val, true); v != nil && *v >= -15 && *v <= 15 {
			return v
		}
		return nil
	})
}

func extractOpticalTemp(raw map[string]interface{}) *float64 {
	if _, vp := findFirstInTree(raw, []string{"VirtualParameters.Temperature"}); vp != "" {
		if v := parseOpticalTemperature("VirtualParameters.Temperature", vp); v != nil {
			return v
		}
	}
	tempPath, tempStr := findFirstInTree(raw, []string{
		"InternetGatewayDevice.WANDevice.1.X_ZTE-FTTH_WANPONInterfaceConfig.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_ZTE_COM_WANPONInterfaceConfig.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_ZTE-FTTH_WANPONInterfaceConfig.Temperature",
		"InternetGatewayDevice.DeviceInfo.MemoryStatus.Temperature",
		"InternetGatewayDevice.DeviceInfo.X_ZTE_COM_DeviceInfo.Temperature",
		"InternetGatewayDevice.DeviceInfo.Temperature",
		"InternetGatewayDevice.WANDevice.1.X_GponInterfaceConfig.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_GponInterafceConfig.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_HW_DEBUG.SMP.OPTIC.Temperature",
		"InternetGatewayDevice.WANDevice.1.X_HW_PON_INTERFACECONFIG.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_EponInterfaceConfig.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_GponInterfaceConfig.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_EponInterfaceConfig.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_GponInterfaceConfig.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_FH_PON.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_ONU.PON.TransceiverTemperature",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_ONU.PON.Temperature",
		"Device.Optical.Interface.1.TransceiverTemperature",
		"Device.DeviceInfo.TemperatureStatus.TemperatureSensor.1.Value",
	})
	if v := parseOpticalTemperature(tempPath, tempStr); v != nil {
		return v
	}
	return scanOpticalMetricInTree(raw, []string{"InternetGatewayDevice.WANDevice", "Device.Optical", "InternetGatewayDevice.DeviceInfo", "Device.DeviceInfo"}, func(path, key, val string) *float64 {
		if !matchesOpticalKey(key, []string{"transceivertemperature", "optictemperature", "pontemperature", "temperature"}) {
			return nil
		}
		// Avoid misclassifying X_*/generic SFF-8472 1/256 °C when value >= 5120
		if v := parseOpticalTemperatureDynamic(path, val); v != nil {
			return v
		}
		return nil
	})
}

func extractOpticalVoltage(raw map[string]interface{}) *float64 {
	if _, vp := findFirstInTree(raw, []string{"VirtualParameters.SupplyVoltage"}); vp != "" {
		if v := parseOpticalVoltage(vp); v != nil {
			return v
		}
	}
	voltStr := findStringInTree(raw, []string{
		"InternetGatewayDevice.WANDevice.1.X_ZTE-FTTH_WANPONInterfaceConfig.TransceiverVoltage",
		"InternetGatewayDevice.WANDevice.1.X_ZTE_COM_WANPONInterfaceConfig.TransceiverVoltage",
		"InternetGatewayDevice.WANDevice.1.X_ZTE-FTTH_WANPONInterfaceConfig.SupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_GponInterafceConfig.SupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_GponInterfaceConfig.SupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_GponInterfaceConfig.TransceiverSupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_GponInterafceConfig.TransceiverSupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_GponInterfaceConfig.TransceiverVoltage",
		"InternetGatewayDevice.WANDevice.1.X_GponInterafceConfig.TransceiverVoltage",
		"InternetGatewayDevice.WANDevice.1.X_HW_DEBUG.SMP.OPTIC.Voltage",
		"InternetGatewayDevice.WANDevice.1.X_HW_PON_INTERFACECONFIG.SupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_HW_PON_INTERFACECONFIG.TransceiverSupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_EponInterfaceConfig.SupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_EponInterfaceConfig.SupplyVottage",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_EponInterfaceConfig.TransceiverVoltage",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_GponInterfaceConfig.SupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_GponInterfaceConfig.SupplyVottage",
		"InternetGatewayDevice.WANDevice.1.X_CT-COM_GponInterfaceConfig.TransceiverVoltage",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_EponInterfaceConfig.SupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_EponInterfaceConfig.SupplyVottage",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_EponInterfaceConfig.TransceiverVoltage",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_GponInterfaceConfig.SupplyVoltage",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_GponInterfaceConfig.SupplyVottage",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_GponInterfaceConfig.TransceiverVoltage",
		"InternetGatewayDevice.WANDevice.1.X_FH_PON.TransceiverVoltage",
		"InternetGatewayDevice.WANDevice.1.X_CMCC_ONU.PON.TransceiverVoltage",
		"Device.Optical.Interface.1.TransceiverSupplyVoltage",
		"Device.Optical.Interface.1.TransceiverVoltage",
	})
	if v := parseOpticalVoltage(voltStr); v != nil {
		return v
	}
	return scanOpticalMetricInTree(raw, []string{"InternetGatewayDevice.WANDevice", "Device.Optical"}, func(_, key, val string) *float64 {
		if !matchesOpticalKey(key, []string{"supplyvoltage", "supplyvottage", "transceivervoltage", "transceiversupplyvoltage", "opticvoltage", "voltage"}) {
			return nil
		}
		return parseOpticalVoltage(val)
	})
}

func parseOpticalVoltage(rawVal string) *float64 {
	if rawVal == "" {
		return nil
	}
	f, err := strconv.ParseFloat(rawVal, 64)
	if err != nil {
		return nil
	}
	switch {
	case f > 10000:
		f = f / 10000.0 // 100 uV (e.g. 32910 -> 3.291V)
	case f > 50:
		f = f / 1000.0 // mV (e.g. 3227 -> 3.227V)
	}
	if f >= 0.5 && f <= 15.0 {
		return &f
	}
	return nil
}

func parseOpticalPowerDynamic(path, rawVal string, isTX bool) *float64 {
	if rawVal == "" {
		return nil
	}
	f, err := strconv.ParseFloat(rawVal, 64)
	if err != nil {
		return nil
	}
	isVendorCustom := strings.Contains(path, ".X_")
	if isVendorCustom {
		if !isTX && f > 5 {
			dbm := 10.0 * math.Log10(f*0.0001)
			return &dbm
		}
		if isTX && f >= 1000 {
			dbm := 10.0 * math.Log10(f*0.0001)
			return &dbm
		}
	}
	return parseOpticalPower(path, rawVal)
}

func parseOpticalTemperatureDynamic(path, rawVal string) *float64 {
	if rawVal == "" {
		return nil
	}
	f, err := strconv.ParseFloat(rawVal, 64)
	if err != nil {
		return nil
	}
	if strings.Contains(path, ".X_") && f >= 5120 && f <= 22000 {
		c := f / 256.0
		if c >= -20 && c <= 125 {
			return &c
		}
	}
	return parseOpticalTemperature(path, rawVal)
}

func matchesOpticalKey(key string, allowed []string) bool {
	norm := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "_", ""), "-", ""))
	for _, blocked := range []string{"threshold", "alarm", "max", "min", "high", "low", "warn", "bias", "current", "offset"} {
		if strings.Contains(norm, blocked) {
			return false
		}
	}
	for _, candidate := range allowed {
		if norm == candidate {
			return true
		}
	}
	return false
}

func scanOpticalMetricInTree(
	raw map[string]interface{},
	roots []string,
	matcher func(path, key, val string) *float64,
) *float64 {
	for _, root := range roots {
		sub := getSubMap(raw, root)
		if sub == nil {
			continue
		}
		if res := walkMetricTree(sub, root, 0, matcher); res != nil {
			return res
		}
	}
	return nil
}

func walkMetricTree(
	node map[string]interface{},
	prefix string,
	depth int,
	matcher func(path, key, val string) *float64,
) *float64 {
	if depth > 6 || node == nil {
		return nil
	}
	keys := make([]string, 0, len(node))
	for k := range node {
		if strings.HasPrefix(k, "_") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		child := node[k]
		childPath := prefix + "." + k
		childMap, ok := child.(map[string]interface{})
		if ok {
			if v, hasVal := childMap["_value"]; hasVal && v != nil {
				strVal := strings.TrimSpace(fmt.Sprintf("%v", v))
				if strVal != "" && strVal != "<nil>" {
					if parsed := matcher(childPath, k, strVal); parsed != nil {
						return parsed
					}
				}
			}
			if res := walkMetricTree(childMap, childPath, depth+1, matcher); res != nil {
				return res
			}
			continue
		}
		if child != nil {
			strVal := strings.TrimSpace(fmt.Sprintf("%v", child))
			if strVal != "" && strVal != "<nil>" {
				if parsed := matcher(childPath, k, strVal); parsed != nil {
					return parsed
				}
			}
		}
	}
	return nil
}

func getSubMap(m map[string]interface{}, path string) map[string]interface{} {
	if m == nil || path == "" {
		return nil
	}
	var current interface{} = m
	for _, part := range strings.Split(path, ".") {
		currMap, ok := current.(map[string]interface{})
		if !ok {
			return nil
		}
		current, ok = currMap[part]
		if !ok || current == nil {
			return nil
		}
	}
	res, _ := current.(map[string]interface{})
	return res
}

func sortedNumericKeys(m map[string]interface{}) []int {
	if len(m) == 0 {
		return nil
	}
	var indices []int
	for k := range m {
		if strings.HasPrefix(k, "_") {
			continue
		}
		if idx, err := strconv.Atoi(k); err == nil && idx > 0 {
			indices = append(indices, idx)
		}
	}
	sort.Ints(indices)
	return indices
}

func collectNumericIndices(raw map[string]interface{}, paths []string) []int {
	seen := make(map[int]struct{})
	var merged []int
	for _, p := range paths {
		for _, idx := range sortedNumericKeys(getSubMap(raw, p)) {
			if _, exists := seen[idx]; !exists {
				seen[idx] = struct{}{}
				merged = append(merged, idx)
			}
		}
	}
	sort.Ints(merged)
	return merged
}

func hasScannedOpticalTree(raw map[string]interface{}) bool {
	if raw == nil {
		return false
	}
	if getSubMap(raw, "Device.Optical.Interface") != nil {
		return true
	}
	wan1 := getSubMap(raw, "InternetGatewayDevice.WANDevice.1")
	if wan1 == nil {
		return false
	}
	nonConnChildren := 0
	for k := range wan1 {
		if strings.HasPrefix(k, "_") || k == "WANConnectionDevice" {
			continue
		}
		nonConnChildren++
		upper := strings.ToUpper(k)
		if strings.Contains(upper, "PON") || strings.Contains(upper, "OPTIC") ||
			strings.Contains(upper, "EPON") || strings.Contains(upper, "GPON") ||
			strings.HasPrefix(upper, "X_") {
			return true
		}
	}
	return nonConnChildren >= 2
}

const telemetrySyncGraceWindow = 120 * time.Second

func resolveTelemetrySyncStart(raw map[string]interface{}, dev genieacs.DeviceSummary) time.Time {
	if dev.OnlineAt != nil && !dev.OnlineAt.IsZero() {
		return *dev.OnlineAt
	}
	if regStr := getString(raw, "_registered"); regStr != "" {
		if t, err := time.Parse(time.RFC3339Nano, regStr); err == nil {
			return t
		}
	}
	return dev.LastInform
}

func computeTelemetryStatus(raw map[string]interface{}, dev genieacs.DeviceSummary) (string, string) {
	hasOptical := dev.RxPowerDBm != nil || dev.TxPowerDBm != nil
	hasWiFiOrWAN := dev.SSID != "" || len(dev.SSIDList) > 0 || len(dev.WANList) > 0
	hasWiFiTree := getSubMap(raw, "InternetGatewayDevice.LANDevice.1.WLANConfiguration") != nil ||
		getSubMap(raw, "Device.WiFi.SSID") != nil

	if dev.Status != "online" {
		if !hasOptical && !hasWiFiOrWAN {
			return "offline_unsynced", "Modem offline sebelum sinkronisasi telemetri awal selesai"
		}
		if !hasOptical {
			return "offline_unsynced", "Data redaman optik belum tersinkron saat modem terakhir online"
		}
		return "ready", ""
	}

	syncStart := resolveTelemetrySyncStart(raw, dev)
	withinSyncWindow := !syncStart.IsZero() && time.Since(syncStart) <= telemetrySyncGraceWindow

	if hasOptical {
		if dev.SSID == "" && len(dev.SSIDList) == 0 && !hasWiFiTree && withinSyncWindow {
			return "syncing", "Redaman optik terbaca, menunggu sinkronisasi data WiFi/SSID dari ACS..."
		}
		return "ready", ""
	}

	if hasScannedOpticalTree(raw) || !withinSyncWindow {
		return "unsupported", "Parameter optik tidak terbaca / tidak diekspos modem via TR-069"
	}
	return "syncing", "Modem online, menunggu ACS mengambil parameter optik & WiFi..."
}
