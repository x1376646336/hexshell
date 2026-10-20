#import <Cocoa/Cocoa.h>
#import <sys/stat.h>

@interface ZOCAdapterDelegate : NSObject <NSApplicationDelegate>
@property(nonatomic, assign) BOOL relayed;
@property(nonatomic, assign) BOOL finishedLaunching;
@property(nonatomic, copy) NSArray<NSString *> *startupArguments;
@end

@implementation ZOCAdapterDelegate

- (void)applicationDidFinishLaunching:(NSNotification *)notification {
	self.finishedLaunching = YES;
	NSArray<NSString *> *arguments = self.startupArguments ?: @[];
    if (arguments.count > 0) {
        NSMutableArray<NSString *> *files = [NSMutableArray array];
        for (NSString *argument in arguments) {
            if ([NSFileManager.defaultManager fileExistsAtPath:argument]) {
                [files addObject:argument];
            }
        }
        [self relayArguments:arguments URLs:@[] files:files];
        return;
    }
    [self performSelector:@selector(terminate) withObject:nil afterDelay:8.0];
}

- (void)application:(NSApplication *)application openURLs:(NSArray<NSURL *> *)urls {
    NSMutableArray<NSString *> *rawURLs = [NSMutableArray array];
    NSMutableArray<NSString *> *files = [NSMutableArray array];
    for (NSURL *url in urls) {
        [rawURLs addObject:url.absoluteString ?: @""];
        if (url.fileURL) {
            [files addObject:url.path ?: @""];
        }
    }
    [self relayArguments:@[] URLs:rawURLs files:files];
}

- (void)application:(NSApplication *)sender openFiles:(NSArray<NSString *> *)filenames {
	// AppKit 会把直接执行时的普通参数先解释成文件事件；稍后统一转交完整启动参数。
	if (!self.finishedLaunching && self.startupArguments.count > 0) {
		[sender replyToOpenOrPrint:NSApplicationDelegateReplySuccess];
		return;
	}
    [self relayArguments:@[] URLs:@[] files:filenames];
    [sender replyToOpenOrPrint:NSApplicationDelegateReplySuccess];
}

- (void)relayArguments:(NSArray<NSString *> *)arguments
                  URLs:(NSArray<NSString *> *)urls
                 files:(NSArray<NSString *> *)files {
    if (self.relayed) {
        return;
    }
    self.relayed = YES;
    [NSObject cancelPreviousPerformRequestsWithTarget:self selector:@selector(terminate) object:nil];

    NSError *error = nil;
    NSURL *handoff = [self writeEnvelopeWithArguments:arguments URLs:urls files:files error:&error];
    if (handoff == nil) {
        [self showError:@"无法转交连接请求" detail:error.localizedDescription ?: @"无法创建一次性交接文件"];
        return;
    }
    NSURL *hexShell = [self findHexShell];
    if (hexShell == nil) {
        [NSFileManager.defaultManager removeItemAtURL:handoff error:nil];
        [self showError:@"找不到 HexShell" detail:@"请先构建 HexShell，或将 hexshell.app 放到“应用程序”目录。"];
        return;
    }

    NSWorkspaceOpenConfiguration *configuration = [NSWorkspaceOpenConfiguration configuration];
    configuration.activates = YES;
    // 即使主程序已经运行，也创建一个由 Wails 单实例锁接管的进程来转交文件路径。
    configuration.createsNewApplicationInstance = YES;
    configuration.arguments = @[@"--hexshell-external-file", handoff.path];
    __weak typeof(self) weakSelf = self;
    [NSWorkspace.sharedWorkspace openApplicationAtURL:hexShell
                                        configuration:configuration
                                    completionHandler:^(NSRunningApplication *application, NSError *launchError) {
        ZOCAdapterDelegate *strongSelf = weakSelf;
        if (launchError != nil) {
            [NSFileManager.defaultManager removeItemAtURL:handoff error:nil];
            [strongSelf showError:@"无法启动 HexShell" detail:launchError.localizedDescription];
            return;
        }
        [strongSelf performSelectorOnMainThread:@selector(scheduleTermination)
                                     withObject:nil
                                  waitUntilDone:NO];
    }];
}

- (NSURL *)writeEnvelopeWithArguments:(NSArray<NSString *> *)arguments
                                 URLs:(NSArray<NSString *> *)urls
                                files:(NSArray<NSString *> *)files
                                error:(NSError **)error {
    NSFileManager *manager = NSFileManager.defaultManager;
    NSURL *directory = [manager.temporaryDirectory URLByAppendingPathComponent:@"com.hexshell.zoc-adapter"
                                                                    isDirectory:YES];
    if (![manager createDirectoryAtURL:directory
            withIntermediateDirectories:YES
                             attributes:@{NSFilePosixPermissions: @0700}
                                  error:error]) {
        return nil;
    }
    chmod(directory.fileSystemRepresentation, S_IRWXU);

    NSDictionary *envelope = @{
        @"version": @1,
        @"source": @"zoc-adapter",
        @"receivedAt": [NSISO8601DateFormatter stringFromDate:NSDate.date
                                                     timeZone:NSTimeZone.localTimeZone
                                                formatOptions:NSISO8601DateFormatWithInternetDateTime],
        @"args": arguments,
        @"urls": urls,
        @"files": files,
        @"workingDirectory": manager.currentDirectoryPath,
    };
    NSData *data = [NSJSONSerialization dataWithJSONObject:envelope options:0 error:error];
    if (data == nil) {
        return nil;
    }
    NSURL *output = [[directory URLByAppendingPathComponent:NSUUID.UUID.UUIDString]
        URLByAppendingPathExtension:@"json"];
    if (![data writeToURL:output options:NSDataWritingAtomic error:error]) {
        return nil;
    }
    chmod(output.fileSystemRepresentation, S_IRUSR | S_IWUSR);
    return output;
}

- (NSURL *)findHexShell {
    NSFileManager *manager = NSFileManager.defaultManager;
    NSMutableArray<NSURL *> *candidates = [NSMutableArray array];
    NSString *configured = [NSBundle.mainBundle objectForInfoDictionaryKey:@"HexShellTargetPath"];
    if (configured.length > 0) {
        [candidates addObject:[NSURL fileURLWithPath:configured]];
    }
    NSURL *siblingDirectory = NSBundle.mainBundle.bundleURL.URLByDeletingLastPathComponent;
    [candidates addObject:[siblingDirectory URLByAppendingPathComponent:@"hexshell.app"]];
    [candidates addObject:[siblingDirectory URLByAppendingPathComponent:@"HexShell.app"]];
    NSURL *home = manager.homeDirectoryForCurrentUser;
    [candidates addObject:[home URLByAppendingPathComponent:@"Applications/hexshell.app"]];
    [candidates addObject:[home URLByAppendingPathComponent:@"Applications/HexShell.app"]];
    [candidates addObject:[NSURL fileURLWithPath:@"/Applications/hexshell.app"]];
    [candidates addObject:[NSURL fileURLWithPath:@"/Applications/HexShell.app"]];
    NSURL *registered = [NSWorkspace.sharedWorkspace URLForApplicationWithBundleIdentifier:@"com.wails.hexshell"];
    if (registered != nil) {
        [candidates addObject:registered];
    }
    for (NSURL *candidate in candidates) {
        if ([manager fileExistsAtPath:candidate.path]) {
            return candidate;
        }
    }
    return nil;
}

- (void)showError:(NSString *)message detail:(NSString *)detail {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp activateIgnoringOtherApps:YES];
        NSAlert *alert = [[NSAlert alloc] init];
        alert.alertStyle = NSAlertStyleWarning;
        alert.messageText = message;
        alert.informativeText = detail ?: @"";
        [alert addButtonWithTitle:@"知道了"];
        [alert runModal];
        [NSApp terminate:nil];
    });
}

- (void)scheduleTermination {
    [self performSelector:@selector(terminate) withObject:nil afterDelay:0.5];
}

- (void)terminate {
    [NSApp terminate:nil];
}

@end

int main(int argc, const char *argv[]) {
    @autoreleasepool {
        NSApplication *application = NSApplication.sharedApplication;
        ZOCAdapterDelegate *delegate = [[ZOCAdapterDelegate alloc] init];
		NSMutableArray<NSString *> *startupArguments = [NSMutableArray array];
		for (NSUInteger index = 1; index < NSProcessInfo.processInfo.arguments.count; index++) {
			NSString *argument = NSProcessInfo.processInfo.arguments[index];
			if (![argument hasPrefix:@"-psn_"]) {
				[startupArguments addObject:argument];
			}
		}
		delegate.startupArguments = startupArguments;
        application.delegate = delegate;
        [application setActivationPolicy:NSApplicationActivationPolicyAccessory];
        [application run];
    }
    return 0;
}
