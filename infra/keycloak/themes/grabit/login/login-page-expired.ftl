<!DOCTYPE html>
<html lang="${(locale.currentLanguageTag)!'ru'}">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1, shrink-to-fit=no">
    <title>GrabIt — Сессия истекла</title>
    <link rel="stylesheet" href="${url.resourcesPath}/css/grabit.css">
</head>
<body>
<div class="page-wrap">

    <div class="brand">
        <span class="brand-name">GrabIt</span>
    </div>

    <div class="card">
        <span class="status-icon">⏱️</span>
        <div class="status-title">Сессия истекла</div>
        <div class="status-body">
            Время ожидания на странице входа истекло. Пожалуйста, начните процесс авторизации заново.
        </div>

        <a id="loginRestartLink" href="${loginRestartForwardUrl!}" class="btn-primary">
            Начать заново
        </a>
        <#if loginUrl?has_content>
            <a id="loginContinueLink" href="${loginUrl}" class="btn-secondary">
                Вернуться к входу
            </a>
        </#if>
    </div>

</div>
</body>
</html>