package main

import (
	"flag"

	"github.com/DeleteElf/zero-config/config/configmodel"
	"github.com/DeleteElf/zero-config/rest/routes/configroute"
	"github.com/DeleteElf/zero-config/rpchandles/config"
	"github.com/DeleteElf/zero-config/rpchandles/configclient"
	"github.com/DeleteElf/zero-config/server/rpc/configserver"
	"github.com/DeleteElf/zero-config/workers"
	"github.com/DeleteElf/zero-config/workers/etl"
	"github.com/DeleteElf/zero-core/ado"
	"github.com/DeleteElf/zero-core/cfg"
	"github.com/DeleteElf/zero-core/entities"
	"github.com/DeleteElf/zero-file/business/fileconfig"
	"github.com/DeleteElf/zero-file/business/filemodel"
	"github.com/DeleteElf/zero-file/client/rpc/fileclient"
	"github.com/DeleteElf/zero-file/rest/routes/fileroute"
	"github.com/DeleteElf/zero-file/rpchandles/file"
	"github.com/DeleteElf/zero-file/server/rpc/fileserver"
	"github.com/DeleteElf/zero-stock/business/stockmodel"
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
		serviceCfg.ServiceType = cfg.ServiceType(*serviceType) //命令行优先级高于配置文件，这样我们可以通过命令行来启动不同的形态
	}
	var appCfg AppPluginConfig
	conf.MustLoad(*configFile, &appCfg) //加载app插件配置
	//模仿 class.ForName 需要带上包名！
	entities.GetDefaultModelFactory().Register("sys.UserInfo", entities.UserInfo{})   //注册用户对象，如果不想注册，只能走ado.DataTable
	entities.GetDefaultModelFactory().Register("file.FileInfo", filemodel.FileInfo{}) //注册文件对象
	entities.GetDefaultModelFactory().Register("config.JsonItem", configmodel.JsonItem{})
	entities.GetDefaultModelFactory().Register("config.JsonTree", configmodel.JsonTree{})

	entities.GetDefaultModelFactory().Register("etl.SendRestWorker", etl.SendRestWorker{})

	entities.GetDefaultModelFactory().Register("stock.Company", stockmodel.Company{})
	entities.GetDefaultModelFactory().Register("stock.Quote", stockmodel.Quote{})

	switch serviceCfg.ServiceType {
	case cfg.RpcClient:
		var clientConf ctx.RpcClientConf
		conf.MustLoad(*configFile, &clientConf)
		s := rest.MustNewServer(clientConf.RestConf) //初始化服务
		//loghelper.InitLog()
		sc := ctx.NewServiceContext(&clientConf)
		sc.Middlewares["auth"] = middleware.NewAuthInterceptor(sc.RedisClient, clientConf.SessionTime).Handle

		s.Use(middleware.NewCorsMiddleware().Handle) //全局注册

		if clientConf.Plugins["user"] {
			sc.Services["user"] = ctx.ServiceObject{
				Name:               "UserServicePlugin",
				Version:            "1.0",
				Enabled:            true,
				SupportServiceType: cfg.RpcClient,
				Service:            userclient.NewUserService(zrpc.MustNewClient(clientConf.RpcClientConfig)), //需要对每个rpc服务进行注册
			}
			userroute.RegisterUserHandlers(s, sc, true)
		}
		if clientConf.Plugins["character"] {
			sc.Services["character"] = ctx.ServiceObject{
				Name:               "CharacterServicePlugin",
				Version:            "1.0",
				Enabled:            true,
				SupportServiceType: cfg.RpcClient,
				Service:            characterclient.NewCharacterService(zrpc.MustNewClient(clientConf.RpcClientConfig)), //需要对每个rpc服务进行注册
			}
			characterroute.RegisterCharacterHandlers(s, sc)
		}
		if clientConf.Plugins["config"] {
			sc.Services["config"] = ctx.ServiceObject{
				Name:               "ConfigServicePlugin",
				Version:            "1.0",
				Enabled:            true,
				SupportServiceType: cfg.RpcClient,
				Service:            configclient.NewConfigService(zrpc.MustNewClient(clientConf.RpcClientConfig)), //需要对每个rpc服务进行注册
			}
			fileroute.RegisterFileHandlers(s, sc, appCfg.File)
		}
		if clientConf.Plugins["file"] {
			sc.Services["file"] = ctx.ServiceObject{
				Name:               "FileServicePlugin",
				Version:            "1.0",
				Enabled:            true,
				SupportServiceType: cfg.RpcClient,
				Service:            fileclient.NewFileService(zrpc.MustNewClient(clientConf.RpcClientConfig)), //需要对每个rpc服务进行注册
			}
			fileroute.RegisterFileHandlers(s, sc, appCfg.File)
		}
		defer s.Stop()
		loghelper.Infof("rpc 客户端启动！！！监听地址%s:%d...", clientConf.Host, clientConf.Port)
		s.Start()
	case cfg.RpcServer:
		var serverConf ctx.RpcServerConf
		conf.MustLoad(*configFile, &serverConf)
		sc := ctx.NewServiceContext(serverConf)
		ado.InitDataFactory(serverConf.DbConfig)   //初始化数据库
		err := saas.GetPassportService().InitKey() //初始化saas服务
		if err != nil {
			loghelper.Errorf("初始化密钥发生错误:%s", err.Error())
			return
		}
		s := zrpc.MustNewServer(serverConf.RpcServerConf, func(grpcServer *grpc.Server) {
			//在这里进行多个服务的实际注册
			if serverConf.Plugins["user"] {
				user.RegisterUserServiceServer(grpcServer, userserver.NewUserService(sc))
			}
			if serverConf.Plugins["character"] {
				character.RegisterCharacterServiceServer(grpcServer, charactersever.NewCharacterService(sc))
			}
			if serverConf.Plugins["config"] {
				config.RegisterConfigServiceServer(grpcServer, configserver.NewConfigService(sc))
			}
			if serverConf.Plugins["file"] {
				file.RegisterFileServiceServer(grpcServer, fileserver.NewFileService(sc))
			}
			if serverConf.Mode == service.DevMode || serverConf.Mode == service.TestMode {
				reflection.Register(grpcServer)
			}
		})
		//loghelper.InitLog() //要读取完RpcServerConf 后才能正确打印日志！
		defer s.Stop()
		loghelper.Infof("rpc服务启动！！！监听地址%s...", serverConf.ListenOn)
		s.Start()
	case cfg.Rest:
		var restConf ctx.RestConf
		conf.MustLoad(*configFile, &restConf)

		s := rest.MustNewServer(restConf.RestConf) //初始化服务
		sc := ctx.NewServiceContext(restConf)
		err := saas.GetPassportService().InitKey() //初始化saas服务
		if err != nil {
			loghelper.Errorf("初始化密钥发生错误:%s", err.Error())
			return
		}
		s.Use(middleware.NewCorsMiddleware().Handle) //全局注册正常的请求

		sc.Middlewares["auth"] = middleware.NewAuthInterceptor(sc.RedisClient, restConf.SessionTime).Handle

		if restConf.Plugins["user"] {
			userroute.RegisterUserHandlers(s, sc, true)
		}
		if restConf.Plugins["character"] {
			characterroute.RegisterCharacterHandlers(s, sc)
		}
		if restConf.Plugins["config"] {
			configroute.RegisterHandlers(s, sc)
		}
		if restConf.Plugins["file"] {
			fileroute.RegisterFileHandlers(s, sc, appCfg.File)
		}
		if restConf.GetSwaggerConf().Enabled {
			swagger.RegisterDocsHandlers(s)
		}
		defer s.Stop()
		loghelper.Infof("网站启动！！！监听地址%s:%d...", restConf.Host, restConf.Port)

		if restConf.EtlConf.Enabled {
			scheduler := workers.NewScheduler(&restConf.EtlConf)
			scheduler.Start()
		}
		s.Start()
	}
}
