package tools

import "strings"

var deviceBrief = []string{"id", "systemName", "displayName", "dnsName", "nodeClass", "organizationId", "locationId", "offline", "lastContact", "approvalStatus"}

var inventoryTools = []Tool{
	{Name: "ninjaone_organization", Group: "inventory", Title: "Organizations",
		Description: "NinjaOne organizations (the customers or sites that own locations and devices).",
		Views: append([]View{
			{Action: "list", Help: "all organizations.", Path: "/v2/organizations", Paging: After,
				Brief: []string{"id", "name", "description", "nodeApprovalMode"}},
			{Action: "list_detailed", Help: "all organizations in full, each with its locations, policies and settings.", Path: "/v2/organizations-detailed", Paging: After},
			{Action: "get", Help: "one organization (id) with its locations, policies and settings.", Path: "/v2/organization/{id}", Single: true},
			{Action: "locations", Help: "the locations of organization id.", Path: "/v2/organization/{id}/locations"},
			{Action: "devices", Help: "the devices of organization id.", Path: "/v2/organization/{id}/devices", Paging: After, Brief: deviceBrief},
			{Action: "end_users", Help: "the end users of organization id.", Path: "/v2/organization/{id}/end-users"},
		}, orgAdminViews...)},
	{Name: "ninjaone_location", Group: "inventory", Title: "Locations",
		Description: "NinjaOne locations across all organizations. For one organization's locations use ninjaone_organization action locations.",
		Views: []View{
			{Action: "list", Help: "all locations, with organizationId.", Path: "/v2/locations", Paging: After,
				Brief: []string{"id", "name", "organizationId", "address", "description"}},
		}},
	{Name: "ninjaone_device", Group: "inventory", Title: "Devices",
		Description: "Devices managed by NinjaOne. To find one by name, user or IP use search; to select by organization, location, role, class or status use list with df.",
		Views: append([]View{
			{Action: "list", Help: "devices matching df (or all). Brief items include lastContact and offline.", Path: "/v2/devices", Paging: After, DF: true, Brief: deviceBrief},
			{Action: "list_detailed", Help: "devices matching df in full: OS, system (make, model, serial), processors, volumes, IPs, last logged-on user. Large items: pass fields or a narrow df.",
				Path: "/v2/devices-detailed", Paging: After, DF: true},
			{Action: "search", Help: "free-text search by name, logged-on user or IP: query {\"q\": \"...\"}.", Path: "/v2/devices/search",
				Items: "devices", LimitParam: "limit", Brief: deviceBrief},
			{Action: "get", Help: "one device (id) in full, plus _dashboard_url linking to it in the NinjaOne console.", Path: "/v2/device/{id}", Single: true, DeepLink: true},
		}, deviceAdminViews...)},
	{Name: "ninjaone_device_detail", Group: "inventory", Title: "Device details",
		Description: "Hardware, software and state of one device (id). For the same data across many devices use ninjaone_report.",
		Views: []View{
			{Action: "disks", Help: "physical disks.", Path: "/v2/device/{id}/disks"},
			{Action: "volumes", Help: "volumes and free space.", Path: "/v2/device/{id}/volumes"},
			{Action: "processors", Help: "CPUs.", Path: "/v2/device/{id}/processors"},
			{Action: "network_interfaces", Help: "network adapters with IPs and MACs.", Path: "/v2/device/{id}/network-interfaces"},
			{Action: "software", Help: "installed software (name, version, publisher, installDate).", Path: "/v2/device/{id}/software",
				Brief: []string{"name", "version", "publisher", "installDate"}},
			{Action: "windows_services", Help: "Windows services and their state; query {\"name\": ..., \"state\": ...}. Brief items omit description (pass fields to get it).", Path: "/v2/device/{id}/windows-services",
				Brief: []string{"name", "displayName", "state", "startType"}},
			{Action: "last_logged_on_user", Help: "the last user to log on.", Path: "/v2/device/{id}/last-logged-on-user", Single: true},
			{Action: "policy_overrides", Help: "policy settings overridden on this device.", Path: "/v2/device/{id}/policy/overrides", Single: true},
			{Action: "geolocation_history", Help: "where the device has been (latitude, longitude, timestamp); query after/before. NinjaOne needs limit 10 or more.",
				Path: "/v2/device/{id}/geolocation/history", Paging: Cursor, Items: "results"},
			{Action: "jobs", Help: "jobs currently running on the device.", Path: "/v2/device/{id}/jobs",
				Brief: []string{"uid", "jobType", "jobStatus", "jobResult", "subject", "message", "createTime", "updateTime"}},
		}},
	{Name: "ninjaone_report", Group: "inventory", Title: "Fleet reports",
		Description: "Fleet-wide reports: one row per device (or per item), filtered by df. Use these instead of looping over devices.",
		Views: reports(
			"computer_systems: make, model, serial number, memory",
			"operating_systems: OS name, build, architecture, last boot",
			"software: installed software; query installedBefore/installedAfter",
			"device_health: health summary; query {\"health\": \"UNHEALTHY\"}",
			"processors: CPUs",
			"disks: physical disks",
			"volumes: volumes and free space",
			"network_interfaces: adapters, IPs, MACs",
			"raid_controllers: RAID controllers",
			"raid_drives: RAID member drives",
			"logged_on_users: who is logged on where",
			"windows_services: Windows services; query name/state",
			"antivirus_status: AV product and state",
			"antivirus_threats: AV detections",
			"policy_overrides: devices with policy overrides",
		)},
	{Name: "ninjaone_lookup", Group: "inventory", Title: "Policies, roles and groups",
		Description: "Lookups that give meaning to ids elsewhere: policyId and its alerting conditions, nodeRoleId (df role = ...), saved groups (df group ...) and third-party software products.",
		Views: []View{
			{Action: "policies", Help: "policies.", Path: "/v2/policies"},
			{Action: "policy_windows_event_conditions", Help: "Windows event log conditions of policy id (which events raise alerts).", Path: "/v2/policies/{id}/condition/windows-event"},
			{Action: "policy_custom_field_conditions", Help: "custom field conditions of policy id (which field values raise alerts).", Path: "/v2/policies/{id}/condition/custom-fields"},
			{Action: "device_roles", Help: "device roles (nodeRoleId).", Path: "/v2/roles"},
			{Action: "groups", Help: "saved device groups (searches).", Path: "/v2/groups"},
			{Action: "group_device_ids", Help: "device ids in group id.", Path: "/v2/group/{id}/device-ids"},
			{Action: "software_products", Help: "third-party software products NinjaOne can patch (productIdentifier in ninjaone_patch).", Path: "/v2/software-products"},
		}},
	{Name: "ninjaone_tag", Group: "inventory", Title: "Asset tags",
		Description: "Asset tags: labels on devices (site, room, role). A device's tags are in ninjaone_device get.",
		Views: []View{
			{Action: "list", Help: "all asset tags (id, name, description).", Path: "/v2/tag", Items: "tags",
				Brief: []string{"id", "name", "description"}},
			{Action: "set_device", Help: "set the tags of device id to exactly body {tagIds: [...]}; tags not listed are removed.", Method: "PUT",
				Path: "/v2/tag/device/{id}", Capability: "documentation", Body: true, Require: []string{"tagIds"}},
			{Action: "merge", Help: "merge tags; body {tagIds, mergeMethod: MERGE_INTO_EXISTING_TAG (mergeIntoTagId) | MERGE_INTO_NEW_TAG (name, description)}. The merged tags are gone.", Method: "POST",
				Path: "/v2/tag/merge", Capability: "documentation", Body: true, Require: []string{"tagIds", "mergeMethod"}, Destructive: true},
			{Action: "delete", Help: "delete tag id, removing it from every asset.", Method: "DELETE",
				Path: "/v2/tag/{id}", Capability: "documentation", Destructive: true},
		}},
	{Name: "ninjaone_software_license", Group: "inventory", Title: "Software licenses",
		Description: "Software licenses tracked in NinjaOne (seats, usage, terms) and who holds them. Dates are epoch milliseconds in bodies.",
		Views: []View{
			{Action: "list", Help: "all licenses with quantity, currentUsage and expiry.", Path: "/v2/software-license/licenses", Paging: PageInfo, Items: "results",
				Brief: []string{"id", "name", "type", "publisher", "vendor", "quantity", "currentUsage", "expired", "daysToExpire"}},
			{Action: "get", Help: "license id in full, with its term and scope.", Path: "/v2/software-license/{id}", Single: true},
			{Action: "assignments", Help: "devices and users holding license id, with lastUsedAt.", Path: "/v2/software-license/{id}/assignments", Paging: PageInfo, Items: "results"},
			{Action: "create", Help: "create a license; body {name, description, type: PER_DEVICE|PER_USER|CUSTOM, purchaseDate, publisherId, vendorId, scope, quantity, currentUsage, term, notificationChannelInfo}.", Method: "POST",
				Path: "/v2/software-license", Capability: "device-admin", Body: true, Require: []string{"name", "type", "quantity"}},
			{Action: "update", Help: "replace license id; body as create (send every field: get it first).", Method: "PUT",
				Path: "/v2/software-license/{id}", Capability: "device-admin", Body: true, Require: []string{"name", "type", "quantity"}},
			{Action: "upsert", Help: "create or update a license by name and assign or remove licensees by name; body {name, type, quantity, publisherName, vendorName, scope, licenseesToAssign, licenseesToRemove, currentLicensees (replaces all)}.", Method: "POST",
				Path: "/v2/software-license/upsert", Capability: "device-admin", Body: true, Require: []string{"name", "type", "quantity", "publisherName", "vendorName", "scope"}},
			{Action: "set_last_usage", Help: "record when licensees last used a license; body {licenseId, licenseeId, licenseeType: NODE|APP_USER|CONTACT, lastUsage (epoch seconds)}, or a list of them.", Method: "PUT",
				Path: "/v2/software-license/assignments/last-usage", Capability: "device-admin", Body: true, Bulk: true},
			{Action: "delete", Help: "delete license id and its assignments.", Method: "DELETE",
				Path: "/v2/software-license/{id}", Capability: "device-admin", Destructive: true},
		}},
	{Name: "ninjaone_user", Group: "inventory", Title: "Users and contacts",
		Description: "NinjaOne technicians, end users, their roles, and contacts.",
		Views: []View{
			{Action: "users", Help: "all users; query userType (TECHNICIAN|END_USER), includeRoles.", Path: "/v2/users",
				Brief: []string{"id", "uid", "firstName", "lastName", "email", "userType", "enabled", "administrator", "organizationId"}},
			{Action: "technicians", Help: "technicians.", Path: "/v2/user/technicians"},
			{Action: "end_users", Help: "end users.", Path: "/v2/user/end-users"},
			{Action: "technician", Help: "one technician (id).", Path: "/v2/user/technician/{id}", Single: true},
			{Action: "end_user", Help: "one end user (id).", Path: "/v2/user/end-user/{id}", Single: true},
			{Action: "roles", Help: "user roles and members; query roleType.", Path: "/v2/user/roles"},
			{Action: "contacts", Help: "contacts.", Path: "/v2/contacts"},
		}},
}

// reports builds one cursor-paged /v2/queries/* view per "name: help" line.
func reports(lines ...string) []View {
	vs := make([]View, len(lines))
	for i, l := range lines {
		name, h, _ := strings.Cut(l, ": ")
		vs[i] = View{Action: name, Help: h + ".", Path: "/v2/queries/" + strings.ReplaceAll(name, "_", "-"),
			Paging: Cursor, Items: "results", DF: true}
	}
	return vs
}
