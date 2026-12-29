// Private PAM service for the camera's timed Dropbear instance only.
#define _GNU_SOURCE
#define PAM_SM_AUTH
#define PAM_SM_ACCOUNT
#include <security/pam_modules.h>
#include <security/pam_ext.h>
#include <arpa/inet.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <sys/time.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

static int root_user(pam_handle_t *p){
    const char *user=NULL;
    return pam_get_user(p,&user,"login: ")==PAM_SUCCESS && user && !strcmp(user,"root");
}

PAM_EXTERN int pam_sm_authenticate(pam_handle_t *p,int flags,int argc,const char **argv){
    (void)flags;(void)argc;(void)argv;
    const void *host=NULL;
    const char *code=NULL;
    struct in_addr ip;
    if(!root_user(p)||pam_get_item(p,PAM_RHOST,&host)!=PAM_SUCCESS||!host||
       inet_pton(AF_INET,host,&ip)!=1)return PAM_AUTH_ERR;
    if(pam_get_authtok(p,PAM_AUTHTOK,&code,"Password: ")!=PAM_SUCCESS||!code||
       strlen(code)!=6||strspn(code,"0123456789")!=6)return PAM_AUTH_ERR;
    int fd=socket(AF_UNIX,SOCK_STREAM|SOCK_CLOEXEC,0);
    if(fd<0)return PAM_AUTH_ERR;
    struct sockaddr_un addr={.sun_family=AF_UNIX,.sun_path="/run/ac204-nas-ui/backup.sock"};
    struct timeval limit={.tv_sec=2};
    char line[64],response[4]={0};
    int n=snprintf(line,sizeof line,"ssh auth %s %s\n",(const char *)host,code);
    int ok=n>0 && n<(int)sizeof line &&
        !setsockopt(fd,SOL_SOCKET,SO_SNDTIMEO,&limit,sizeof limit) &&
        !setsockopt(fd,SOL_SOCKET,SO_RCVTIMEO,&limit,sizeof limit) &&
        !connect(fd,(struct sockaddr*)&addr,sizeof addr) &&
        send(fd,line,n,MSG_NOSIGNAL)==n &&
        recv(fd,response,3,MSG_WAITALL)==3 && !memcmp(response,"ok\n",3);
    explicit_bzero(line,sizeof line);
    close(fd);
    return ok?PAM_SUCCESS:PAM_AUTH_ERR;
}
PAM_EXTERN int pam_sm_setcred(pam_handle_t *p,int flags,int argc,const char **argv){
    (void)p;(void)flags;(void)argc;(void)argv;
    return PAM_SUCCESS;
}
PAM_EXTERN int pam_sm_acct_mgmt(pam_handle_t *p,int flags,int argc,const char **argv){
    (void)flags;(void)argc;(void)argv;
    return root_user(p)?PAM_SUCCESS:PAM_PERM_DENIED;
}
