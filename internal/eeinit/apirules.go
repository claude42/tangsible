package eeinit

// API-style modules: they talk to a service with a Python client library, so
// they usually run on the controller (delegate_to: localhost, hosts:
// localhost) and the library has to be in the image. Found by reading the
// DOCUMENTATION `requirements:` of every plugin of the collections of the
// ansible 2.19 package (2026-12) whose collection ships no requirements.txt
// or ee file for it; the PyPI names were each checked to exist. Import is the
// module the library is imported as (so a base that has it is left alone);
// "" when not sure, which means the package is always added.
type apiRule struct {
	Plugin, Kind, Pip, Import, Service string
}

var apiRules = []apiRule{
	{"community.general.gitlab_*", "module", "python-gitlab", "gitlab", "GitLab"},
	{"community.general.github_repo", "module", "PyGithub", "github", "GitHub"},
	{"community.general.github_webhook", "module", "PyGithub", "github", "GitHub"},
	{"community.general.github_webhook_info", "module", "PyGithub", "github", "GitHub"},
	{"community.general.jenkins_*", "module", "python-jenkins", "jenkins", "Jenkins"},
	{"community.general.influxdb_*", "module", "influxdb", "influxdb", "InfluxDB"},
	{"community.general.mssql_*", "module", "pymssql", "pymssql", "MSSQL"},
	{"community.general.nomad_*", "module", "python-nomad", "nomad", "Nomad"},
	{"community.general.ipmi_*", "module", "pyghmi", "pyghmi", "IPMI"},
	{"community.general.consul", "module", "python-consul", "consul", "Consul"},
	{"community.general.consul_kv", "module", "python-consul", "consul", "Consul"},
	{"community.general.etcd3", "module", "etcd3", "etcd3", "etcd"},
	{"community.general.redis", "module", "redis", "redis", "Redis"},
	{"community.general.znode", "module", "kazoo", "kazoo", "ZooKeeper"},
	{"community.general.one_*", "module", "pyone", "pyone", "OpenNebula"},
	{"community.general.xenserver_*", "module", "XenAPI", "XenAPI", "XenServer"},
	{"community.general.manageiq_*", "module", "manageiq-client", "", "ManageIQ"},
	{"community.general.linode_v4", "module", "linode_api4", "linode_api4", "Linode"},
	{"community.general.packet_*", "module", "packet-python", "packet", "Packet"},
	{"community.general.ovh_*", "module", "ovh", "ovh", "OVH"},
	{"community.general.pagerduty_user", "module", "pdpyras", "pdpyras", "PagerDuty"},
	{"community.general.dnsimple", "module", "dnsimple", "dnsimple", "DNSimple"},
	{"community.general.netcup_dns", "module", "nc-dnsapi", "", "netcup"},
	{"community.general.sendgrid", "module", "sendgrid", "sendgrid", "SendGrid"},
	{"community.general.pushbullet", "module", "pushbullet.py", "pushbullet", "Pushbullet"},
	{"community.general.matrix", "module", "matrix-client", "matrix_client", "Matrix"},
	{"community.general.snmp_facts", "module", "pysnmp", "pysnmp", "SNMP"},
	{"community.general.statsd", "module", "statsd", "statsd", "StatsD"},
	{"community.general.taiga_issue", "module", "python-taiga", "", "Taiga"},
	{"community.general.heroku_collaborator", "module", "heroku3", "heroku3", "Heroku"},
	{"community.general.hpilo_*", "module", "python-hpilo", "hpilo", "HP iLO"},
	{"community.general.spotinst_aws_elastigroup", "module", "spotinst-sdk", "", "Spotinst"},
	{"community.general.sl_vm", "module", "SoftLayer", "", "SoftLayer"},
	{"community.general.omapi_host", "module", "pypureomapi", "", "OMAPI"},
	{"community.general.credstash", "lookup", "credstash", "credstash", "credstash"},
	{"community.general.chef_databag", "lookup", "pychef", "", "Chef"},
	{"community.general.lmdb_kv", "lookup", "lmdb", "lmdb", "LMDB"},
	{"community.general.random_pet", "lookup", "petname", "petname", "petname"},
	{"community.general.tss", "lookup", "python-tss-sdk", "", "Thycotic Secret Server"},
	{"community.general.dsv", "lookup", "python-dsv-sdk", "", "Thycotic DevOps Secrets Vault"},
	{"community.rabbitmq.rabbitmq", "lookup", "pika", "pika", "RabbitMQ"},
	{"community.general.to_prettytable", "filter", "prettytable", "prettytable", "the filter"},
}

func init() {
	for _, a := range apiRules {
		r := Rule{Plugin: a.Plugin, Kind: a.Kind, Pip: []string{a.Pip}, ControllerOnly: a.Kind == "module"}
		if a.Import != "" {
			r.Modules = []string{a.Import}
		}
		switch a.Kind {
		case "module":
			r.Why = "the " + a.Service + " modules need " + a.Pip
		case "lookup":
			r.Why = "the " + a.Service + " lookup needs " + a.Pip
		default:
			r.Why = a.Service + " needs " + a.Pip
		}
		Rules = append(Rules, r)
	}
	Rules = append(Rules,
		Rule{Plugin: "community.docker.docker_compose_v2*", Kind: "module", ControllerOnly: true, System: []string{"docker-cli [platform:fedora platform:dpkg]"}, Binaries: []string{"docker"},
			Todo: "the docker_compose_v2 modules run docker compose: docker-cli is added for Fedora and Debian only (not in RHEL-family repositories), and the compose plugin has its own package (docker-compose-plugin from Docker's repository)",
			Why:  "the docker_compose_v2 modules run the docker CLI with its compose plugin"},
		Rule{Plugin: "community.docker.docker_image_build", Kind: "module", ControllerOnly: true, System: []string{"docker-cli [platform:fedora platform:dpkg]"}, Binaries: []string{"docker"},
			Todo: "docker_image_build runs docker buildx: docker-cli is added for Fedora and Debian only, and buildx has its own package (docker-buildx-plugin from Docker's repository)",
			Why:  "docker_image_build runs the docker CLI with buildx"},
		Rule{Plugin: "community.docker.docker_stack*", Kind: "module", ControllerOnly: true, System: []string{"docker-cli [platform:fedora platform:dpkg]"}, Binaries: []string{"docker"},
			Pip: []string{"jsondiff"}, Modules: []string{"jsondiff"},
			Why: "the docker_stack modules run the docker CLI and need jsondiff (the collection's own requirements list neither)"},
		Rule{Plugin: "containers.podman.*", Kind: "module", ControllerOnly: true, System: []string{"podman"}, Binaries: []string{"podman"}, Why: "the containers.podman modules run podman (on the controller for this task)"},
		Rule{Plugin: "kubernetes.core.helm*", Kind: "module", ControllerOnly: true, System: []string{"helm [platform:fedora]"}, Binaries: []string{"helm"},
			Todo: "the helm modules run helm: added for Fedora only (the package is not in Debian's or UBI's repositories), elsewhere install it with additional_build_steps (https://helm.sh/docs/intro/install/)",
			Why:  "the helm modules run helm"},
	)
}
