package main

import (
	"flag"

	"github.com/DeleteElf/zero-config/config/model"
	"github.com/DeleteElf/zero-config/rest/routes/configroute"
	"github.com/DeleteElf/zero-config/rpchandles/config"
	"github.com/DeleteElf/zero-config/rpchandles/configclient"
	"github.com/DeleteElf/zero-config/server/rpc/configserver"
	"github.com/DeleteElf/zero-core/ado"
	"github.com/DeleteElf/zero-core/entities"
	"github.com/DeleteElf/zero-file/business"
	"github.com/DeleteElf/zero-file/business/fileconfig"
	"github.com/DeleteElf/zero-file/client/rpc/fileclient"
	"github.com/DeleteElf/zero-file/rest/routes/fileroute"
	"github.com/DeleteElf/zero-file/rpchandles/file"
	"github.com/DeleteElf/zero-file/server/rpc/fileserver"
	"github.com/DeleteElf/zero-user/client/rpc/characterclient"
	"github.com/DeleteElf/zero-user/client/rpc/userclient"
	"github.com/DeleteElf/zero-user/rest/routes/characterroute"
	"github.com/DeleteElf/zero-user/rest/routes/userroute"
	"github.com/DeleteElf/zero-user/rpchandles/character"
	"github.com/DeleteElf/zero-user/rpchandles/user"
	"github.com/DeleteElf/zero-user/server/rpc/charactersever"
	"github.com/DeleteElf/zero-user/server/rpc/userserver"
	"github.com/DeleteElf/zero-web-core/business/saas"
	"github.com/DeleteElf/zero-web-core/ctx"
	"github.com/DeleteElf/zero-web-core/middleware"
	"github.com/DeleteElf/zero-web-core/swagger"
	"github.com/zeromicro/go-zero/core/service"
	"google.golang.org/grpc/reflection"

	"github.com/DeleteElf/zero-core/utils/loghelper"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
)

// 定义支持传入的参数
var (
	configFile  = flag.String("f", "etc/config.yaml", "主配置文件")
	serviceType = flag.Int("t", 0, "服务类型: 1=HTTP服务 2=RPC客户端 4=RPC服务")
)

type AppPluginConfig struct {
	File fileconfig.FileConf `json:",optional"` //按需的插件配置，通过RegisterHandlers的扩展独立参数传入
}

func main() {
	flag.Parse() //读取配置文件
	var serviceCfg ctx.ServiceConf
	conf.MustLoad(*configFile, &serviceCfg) //解析配置
	if *serviceType > 0 {                   //如果传递了参数，否则仍使用配置文件
		// ./zero -f etc/config.yaml -t 1    # HTTP 服务
		// ./zero -f etc/config.yaml -t 2    # RPC 客户端
		// ./zero -f etc/config.yaml -t 4    # RPC 服务
		serviceCfg.ServiceType = ctx.ServiceType(*serviceType) //命令行优先级高于配置文件，这样我们可以通过命令行来启动不同的形态
	}
	var appCfg AppPluginConfig
	conf.MustLoad(*configFile, &appCfg) //加载app插件配置
	//模仿 class.ForName 需要带上包名！
	entities.GetDefaultModelFactory().Register("sys.UserInfo", entities.UserInfo{})  //注册用户对象，如果不想注册，只能走ado.DataTable
	entities.GetDefaultModelFactory().Register("file.FileInfo", business.FileInfo{}) //注册文件对象
	entities.GetDefaultModelFactory().Register("config.JsonItem", model.JsonItem{})
	entities.GetDefaultModelFactory().Register("config.JsonTree", model.JsonTree{})

	switch serviceCfg.ServiceType {
	case ctx.RpcClient:
		var cfg ctx.RpcClientConf
		conf.MustLoad(*configFile, &cfg)
		s := rest.MustNewServer(cfg.RestConf) //初始化服务
		loghelper.InitLog()
		sc := ctx.NewServiceContext(&cfg)
		sc.Middlewares["auth"] = middleware.NewAuthInterceptor(sc.RedisClient, cfg.SessionTime).Handle

		s.Use(middleware.NewCorsMiddleware().Handle) //全局注册

		if cfg.Plugins["user"] {
			sc.Services["user"] = ctx.ServiceObject{
				Name:               "UserServicePlugin",
				Version:            "1.0",
				Enabled:            true,
				SupportServiceType: ctx.RpcClient,
				Service:            userclient.NewUserService(zrpc.MustNewClient(cfg.RpcClientConfig)), //需要对每个rpc服务进行注册
			}
			userroute.RegisterUserHandlers(s, sc)
		}
		if cfg.Plugins["character"] {
			sc.Services["character"] = ctx.ServiceObject{
				Name:               "CharacterServicePlugin",
				Version:            "1.0",
				Enabled:            true,
				SupportServiceType: ctx.RpcClient,
				Service:            characterclient.NewCharacterService(zrpc.MustNewClient(cfg.RpcClientConfig)), //需要对每个rpc服务进行注册
			}
			characterroute.RegisterCharacterHandlers(s, sc)
		}
		if cfg.Plugins["config"] {
			sc.Services["config"] = ctx.ServiceObject{
				Name:               "ConfigServicePlugin",
				Version:            "1.0",
				Enabled:            true,
				SupportServiceType: ctx.RpcClient,
				Service:            configclient.NewConfigService(zrpc.MustNewClient(cfg.RpcClientConfig)), //需要对每个rpc服务进行注册
			}
			fileroute.RegisterFileHandlers(s, sc, appCfg.File)
		}
		if cfg.Plugins["file"] {
			sc.Services["file"] = ctx.ServiceObject{
				Name:               "FileServicePlugin",
				Version:            "1.0",
				Enabled:            true,
				SupportServiceType: ctx.RpcClient,
				Service:            fileclient.NewFileService(zrpc.MustNewClient(cfg.RpcClientConfig)), //需要对每个rpc服务进行注册
			}
			fileroute.RegisterFileHandlers(s, sc, appCfg.File)
		}
		defer s.Stop()
		loghelper.Infof("rpc 客户端启动！！！监听地址%s:%d...", cfg.Host, cfg.Port)
		s.Start()
	case ctx.RpcServer:
		var cfg ctx.RpcServerConf
		conf.MustLoad(*configFile, &cfg)
		sc := ctx.NewServiceContext(cfg)
		ado.InitDataFactory(cfg.DbConfig)          //初始化数据库
		err := saas.GetPassportService().InitKey() //初始化saas服务
		if err != nil {
			loghelper.Errorf("初始化密钥发生错误:%s", err.Error())
			return
		}
		s := zrpc.MustNewServer(cfg.RpcServerConf, func(grpcServer *grpc.Server) {
			//在这里进行多个服务的实际注册
			if cfg.Plugins["user"] {
				user.RegisterUserServiceServer(grpcServer, userserver.NewUserService(sc))
			}
			if cfg.Plugins["character"] {
				character.RegisterCharacterServiceServer(grpcServer, charactersever.NewCharacterService(sc))
			}
			if cfg.Plugins["config"] {
				config.RegisterConfigServiceServer(grpcServer, configserver.NewConfigService(sc))
			}
			if cfg.Plugins["file"] {
				file.RegisterFileServiceServer(grpcServer, fileserver.NewFileService(sc))
			}
			if cfg.Mode == service.DevMode || cfg.Mode == service.TestMode {
				reflection.Register(grpcServer)
			}
		})
		loghelper.InitLog() //要读取完RpcServerConf 后才能正确打印日志！
		defer s.Stop()
		loghelper.Infof("rpc服务启动！！！监听地址%s...", cfg.ListenOn)
		s.Start()
	case ctx.Rest:
		var cfg ctx.RestConf
		conf.MustLoad(*configFile, &cfg)
		s := rest.MustNewServer(cfg.RestConf) //初始化服务
		loghelper.InitLog()
		ado.InitDataFactory(cfg.DbConfig)          //初始化数据库
		err := saas.GetPassportService().InitKey() //初始化saas服务
		if err != nil {
			loghelper.Errorf("初始化密钥发生错误:%s", err.Error())
			return
		}
		sc := ctx.NewServiceContext(cfg)
		sc.Middlewares["auth"] = middleware.NewAuthInterceptor(sc.RedisClient, cfg.SessionTime).Handle

		s.Use(middleware.NewCorsMiddleware().Handle) //全局注册

		if cfg.Plugins["user"] {
			userroute.RegisterUserHandlers(s, sc)
		}
		if cfg.Plugins["character"] {
			characterroute.RegisterCharacterHandlers(s, sc)
		}
		if cfg.Plugins["config"] {
			configroute.RegisterHandlers(s, sc)
		}
		if cfg.Plugins["file"] {
			fileroute.RegisterFileHandlers(s, sc, appCfg.File)
		}
		if cfg.GetSwaggerConf().Enabled {
			swagger.RegisterFileHandlers(s, sc)
		}
		defer s.Stop()
		loghelper.Infof("网站启动！！！监听地址%s:%d...", cfg.Host, cfg.Port)
		s.Start()
	}
}
