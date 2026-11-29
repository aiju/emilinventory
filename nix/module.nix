self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.services.emilinventory;
  inherit (lib) mkOption mkEnableOption mkIf types;
  env = {
    EMILINV_DATA = cfg.dataDir;
    EMILINV_LISTEN = cfg.listen;
    EMILINV_BASE_URL = cfg.baseURL;
  };
  # `emilinventory-enroll` prints a one-time passkey setup link (run with sudo).
  enroll = pkgs.writeShellScriptBin "emilinventory-enroll" ''
    exec ${pkgs.util-linux}/bin/runuser -u ${cfg.user} -- env ${
      lib.concatStringsSep " " (lib.mapAttrsToList (k: v: "${k}=${lib.escapeShellArg v}") env)
    } ${lib.getExe cfg.package} enroll "$@"
  '';
in
{
  options.services.emilinventory = {
    enable = mkEnableOption "emilinventory, a home inventory";

    package = mkOption {
      type = types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      description = "The emilinventory package.";
    };

    baseURL = mkOption {
      type = types.str;
      example = "https://inv.aiju.de";
      description = ''
        Public URL of the app. Used for passkeys (must match the browser's
        origin), OAuth and the QR codes on labels, so don't change it once
        labels are printed.
      '';
    };

    listen = mkOption {
      type = types.str;
      default = "127.0.0.1:8080";
      description = "Address to listen on. Put a TLS-terminating reverse proxy in front.";
    };

    dataDir = mkOption {
      type = types.str;
      default = "/var/lib/emilinventory";
      description = "Where the database and photos live.";
    };

    user = mkOption {
      type = types.str;
      default = "emilinventory";
    };

    backup = {
      enable = mkOption {
        type = types.bool;
        default = true;
        description = "Write a daily database snapshot into dataDir/backups (photos are plain files in dataDir/photos).";
      };
      keep = mkOption {
        type = types.int;
        default = 14;
        description = "Number of snapshots to keep.";
      };
    };
  };

  config = mkIf cfg.enable {
    users.users.${cfg.user} = {
      isSystemUser = true;
      group = cfg.user;
      home = cfg.dataDir;
    };
    users.groups.${cfg.user} = { };

    environment.systemPackages = [ enroll ];

    systemd.tmpfiles.rules = [ "d ${cfg.dataDir} 0750 ${cfg.user} ${cfg.user} -" ];

    systemd.services.emilinventory = {
      description = "emilinventory";
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];
      environment = env;
      serviceConfig = {
        ExecStart = "${lib.getExe cfg.package} serve";
        User = cfg.user;
        Group = cfg.user;
        Restart = "on-failure";
        RestartSec = 2;
        ReadWritePaths = [ cfg.dataDir ];
        NoNewPrivileges = true;
        PrivateTmp = true;
        PrivateDevices = true;
        ProtectSystem = "strict";
        ProtectHome = true;
        ProtectKernelTunables = true;
        ProtectKernelModules = true;
        ProtectControlGroups = true;
        RestrictSUIDSGID = true;
        LockPersonality = true;
        RestrictNamespaces = true;
        SystemCallArchitectures = "native";
        UMask = "0027";
      };
    };

    systemd.services.emilinventory-backup = mkIf cfg.backup.enable {
      description = "emilinventory database snapshot";
      environment = env;
      serviceConfig = {
        Type = "oneshot";
        User = cfg.user;
        Group = cfg.user;
        ExecStart = "${lib.getExe cfg.package} backup ${cfg.dataDir}/backups ${toString cfg.backup.keep}";
        ReadWritePaths = [ cfg.dataDir ];
        ProtectSystem = "strict";
        ProtectHome = true;
        PrivateTmp = true;
        NoNewPrivileges = true;
      };
    };

    systemd.timers.emilinventory-backup = mkIf cfg.backup.enable {
      wantedBy = [ "timers.target" ];
      timerConfig = {
        OnCalendar = "daily";
        RandomizedDelaySec = "1h";
        Persistent = true;
      };
    };
  };
}
